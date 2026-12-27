package watch

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/haribo/claude-vigie/internal/presence"
)

// #890. A session moved to the background goes on under a new id in another
// process, and the terminal it was started in stays open. So the old session
// keeps everything that reads as life — a running process, and a registry record
// Claude Code no longer rewrites — and the watcher repeated the status of the
// hand-off on every scan. Two rows per session, one of them a day stale and
// saying `working`.
//
// The transcript shapes are the observed ones (Claude Code 2.1.352); ids and
// times are placeholders (ADR-0016).
const (
	handedOffTurn = `{"sessionId":"s-old","cwd":"/work","type":"assistant","timestamp":"2026-09-15T12:00:00Z","message":{"id":"m1","stop_reason":"end_turn","usage":{"output_tokens":5}}}`
	continuedIn   = `{"type":"continued-in","timestamp":"2026-09-15T12:03:07Z","sessionId":"s-old","continuedInSessionId":"s-new"}`
	laterPrompt   = `{"sessionId":"s-old","type":"user","timestamp":"2026-09-15T13:00:00Z","message":{"role":"user","content":"placeholder"}}`
)

func TestScanEndsASessionContinuedInAnotherSession(t *testing.T) {
	cases := []struct {
		name string
		// listed: Claude Code still lists the old session, on a live process, with
		// the `busy` it had at the hand-off. Otherwise the record is gone and only
		// vigie's own presence mapping says the process is alive.
		listed       bool
		lines        []string
		want         string
		wantDeclared bool
		why          string
	}{
		{
			name: "still listed, frozen on busy", listed: true,
			lines: []string{handedOffTurn, continuedIn},
			want:  "ended", wantDeclared: true,
			why: "the registry record stopped being written at the hand-off and was read as the session's state",
		},
		{
			name: "no longer listed, process alive", listed: false,
			lines: []string{handedOffTurn, continuedIn},
			want:  "ended", wantDeclared: true,
			why: "a quiet session on a live process reads idle for any duration, so this one would never have left",
		},
		{
			name: "spoken to again", listed: true,
			lines: []string{handedOffTurn, continuedIn, laterPrompt},
			want:  "working", wantDeclared: true,
			why: "an exchange after the statement hands the decision back to the registry",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			pid, ps := os.Getpid(), selfStartTime(t)
			if c.listed {
				liveRegistry(t, home, "old.json", "s-old", pid, ps)
			} else if err := presence.Save("s-old", presence.Mapping{PID: pid, StartTime: ps}); err != nil {
				t.Fatal(err)
			}

			root := t.TempDir()
			proj := filepath.Join(root, "proj")
			if err := os.MkdirAll(proj, 0o750); err != nil {
				t.Fatal(err)
			}
			writeLines(t, filepath.Join(proj, "s-old.jsonl"), c.lines)

			reports, err := Scan(root, "m", 100000*time.Hour, time.Now())
			if err != nil {
				t.Fatalf("Scan: %v", err)
			}
			got := reportFor(reports, "s-old")
			if got == nil {
				t.Fatal("no report for the handed-off session")
			}
			if got.Status != c.want {
				t.Errorf("status = %q, want %q — %s (#890)", got.Status, c.want, c.why)
			}
			if got.StatusDeclared != c.wantDeclared {
				t.Errorf("declared = %v, want %v — Claude Code wrote the hand-off, it was not inferred", got.StatusDeclared, c.wantDeclared)
			}
		})
	}
}

// The session ended when it was handed off, not when the turn before it stopped
// and not when the watcher got round to noticing. The report carries the instant
// Claude Code wrote, which is what SEEN and the end time are read from.
func TestScanDatesTheEndAtTheHandOff(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	liveRegistry(t, home, "old.json", "s-old", os.Getpid(), selfStartTime(t))

	root := t.TempDir()
	proj := filepath.Join(root, "proj")
	if err := os.MkdirAll(proj, 0o750); err != nil {
		t.Fatal(err)
	}
	writeLines(t, filepath.Join(proj, "s-old.jsonl"), []string{handedOffTurn, continuedIn})

	reports, err := Scan(root, "m", 100000*time.Hour, time.Now())
	if err != nil {
		t.Fatalf("Scan: %v", err)
	}
	got := reportFor(reports, "s-old")
	if got == nil {
		t.Fatal("no report for the handed-off session")
	}
	if got.Status != "ended" || got.Timestamp != "2026-09-15T12:03:07Z" {
		t.Errorf("status = %q at %s, want ended at 2026-09-15T12:03:07Z (#890)", got.Status, got.Timestamp)
	}
}

// The watcher does not re-read a transcript: it keeps one parser per file and
// feeds it what was appended (#257). So the hand-off reaches it as a line added to
// a transcript it has already parsed, and so does everything written after — the
// path the tests above skip by scanning once.
func TestTheHandOffIsFollowedAcrossScans(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	// Written once: the record is `busy` at every step, as it was on the machine.
	liveRegistry(t, home, "old.json", "s-old", os.Getpid(), selfStartTime(t))

	root := t.TempDir()
	proj := filepath.Join(root, "proj")
	if err := os.MkdirAll(proj, 0o750); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(proj, "s-old.jsonl")

	steps := []struct {
		appended []string
		want     string
		why      string
	}{
		{[]string{handedOffTurn}, "working", "before the hand-off the registry decides"},
		{[]string{continuedIn}, "ended", "the hand-off"},
		{[]string{
			`{"type":"last-prompt","sessionId":"s-old","lastPrompt":"placeholder","leafUuid":"u1"}`,
			`{"type":"cost-state","sessionId":"s-old","totalCostUSD":0}`,
		}, "ended", "metadata appended afterwards is not an exchange"},
		{nil, "ended", "an unchanged transcript, answered from the cached parse"},
		{[]string{laterPrompt}, "working", "an exchange hands the decision back to the registry"},
	}

	sc := newScanner()
	var lines []string
	for i, s := range steps {
		if s.appended != nil {
			lines = append(lines, s.appended...)
			writeLines(t, path, lines)
		}
		reports, err := sc.scan(root, "m", 100000*time.Hour, time.Now())
		if err != nil {
			t.Fatalf("scan %d: %v", i+1, err)
		}
		got := reportFor(reports, "s-old")
		if got == nil {
			t.Fatalf("scan %d: no report for the session", i+1)
		}
		if got.Status != s.want {
			t.Errorf("scan %d: status = %q, want %q — %s (#890)", i+1, got.Status, s.want, s.why)
		}
	}
}
