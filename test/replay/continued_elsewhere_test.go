package replay_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// #890 replayed across the seam, because the board is where it showed: two
// sessions of one fleet were each listed twice, one row live and the other frozen
// on the status it had the evening before.
//
// Each had been moved to the background. Claude Code carried the conversation on
// under a new session id in another process, wrote one `continued-in` line into
// the old transcript, and left the old process running on a registry record it
// never rewrote. Everything vigie reads as life was still there, so the old row
// stayed `working` beside the one that had taken over
// (docs/design/session-lineage.md § 5).
//
// The line shapes are the observed ones (Claude Code 2.1.352); ids, paths and
// the command are placeholders (ADR-0016).
func (f *fleet) writeHandedOffTranscript(sessionID, continuedIn string, lastWrite time.Time) {
	f.t.Helper()
	proj := filepath.Join(f.root, "proj")
	if err := os.MkdirAll(proj, 0o750); err != nil {
		f.t.Fatal(err)
	}
	turn := lastWrite.Add(-3 * time.Second).UTC().Format(time.RFC3339)
	lines := []string{
		fmt.Sprintf(`{"sessionId":%q,"cwd":"/work","type":"assistant","timestamp":%q,"message":{"id":"m1","stop_reason":"tool_use","content":[{"type":"tool_use","id":"toolu_1","name":"Bash","input":{"command":"just code-check"}}],"usage":{"output_tokens":5}}}`, sessionID, turn),
		// Claude Code hands off "after the current tool finishes": the result is
		// in the transcript before the statement is.
		fmt.Sprintf(`{"sessionId":%q,"type":"user","timestamp":%q,"message":{"content":[{"type":"tool_result","tool_use_id":"toolu_1","content":"ok"}]}}`, sessionID, turn),
	}
	if continuedIn != "" {
		lines = append(lines, fmt.Sprintf(
			`{"type":"continued-in","timestamp":%q,"sessionId":%q,"continuedInSessionId":%q}`,
			lastWrite.UTC().Format(time.RFC3339), sessionID, continuedIn))
	}
	p := filepath.Join(proj, sessionID+".jsonl")
	if err := os.WriteFile(p, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		f.t.Fatal(err)
	}
	if err := os.Chtimes(p, lastWrite, lastWrite); err != nil {
		f.t.Fatal(err)
	}
}

func TestASessionMovedToTheBackgroundLeavesTheBoard(t *testing.T) {
	const id = "s-handed-off"
	f := newFleet(t)
	now := time.Date(2026, 9, 15, 12, 0, 0, 0, time.UTC)

	// A turn is running, and both informants say so: the hook from inside the
	// session, the registry from Claude Code's own record. The registry is written
	// once and never again in this test — that is the defect's whole premise.
	f.writeRegistry(id, "busy", "")
	f.hook(id, "UserPromptSubmit", "", now.Add(-time.Minute))
	f.writeHandedOffTranscript(id, "", now.Add(-5*time.Second))
	f.scanAndReport(now)
	if got := f.statusOf(id); got != "working" {
		t.Fatalf("mid-turn the board says %q, want working", got)
	}

	// The hand-off. The old process is still alive and still listed as `busy`.
	handOff := now.Add(time.Minute)
	f.writeHandedOffTranscript(id, "s-successor", handOff)
	f.scanAndReport(handOff.Add(time.Second))
	if got := f.statusOf(id); got != "ended" {
		t.Errorf("after the hand-off the board says %q, want ended — the session is running "+
			"elsewhere under another id, and this row would stay until its terminal is closed (#890)", got)
	}

	// And it stays ended: every later scan re-reads the same frozen `busy`.
	f.scanAndReport(handOff.Add(24 * time.Hour))
	if got := f.statusOf(id); got != "ended" {
		t.Errorf("a day later the board says %q, want ended (#890)", got)
	}
}
