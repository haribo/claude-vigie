package transcript

import "testing"

// #884. Five sessions of one fleet read `working`, DETAIL `background command`,
// with nothing running under them — and they had read it for weeks, across a
// `claude --resume`, because a resumed session keeps its transcript and so keeps
// every launch the parser still holds open.
//
// Each of those launches had ended, and the transcript said so. It said so in
// four forms the parser did not read, because it closed a launch on one shape
// only: a terminal `<status>` carrying the launch's `<tool-use-id>`. Every close
// below is still something written in the transcript — an observation, never a
// clock — so [ADR-0015](../../docs/adr/0015-no-timer-decides-what-vigie-cannot-observe.md)
// holds; what it accepted as a residual was, again, mostly unread signal.
//
// Shapes are the observed ones; the commands and ids are placeholders (ADR-0016).

// A launch the permission layer refused never started. Its result is an error,
// no notification can follow, and the launch stayed open for good.
func TestARefusedBackgroundLaunchClosesOnItsErrorResult(t *testing.T) {
	refusals := map[string]string{
		"denied":     `Permission for this action was denied by the Claude Code auto mode classifier. Reason: placeholder.`,
		"no verdict": `The server-side auto mode classifier gave no verdict (error), so auto mode cannot determine the safety of Bash.`,
	}
	for name, text := range refusals {
		refused := `{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"toolu_bg","is_error":true,"content":"` + text + `"}]}}`
		if info := parseLines(t, bgLaunch, refused); info.BackgroundActive {
			t.Errorf("%s: a launch that never started holds the session `working` for the rest of its life (#884)", name)
		}
	}
}

// `stopped` is how Claude Code reports a single background command it found
// unfinished when a resumed session starts.
func TestAStoppedNotificationClosesTheCommand(t *testing.T) {
	for name, carrier := range map[string]string{
		"user line":  bgNotification("stopped"),
		"attachment": bgAttachmentNotification("stopped"),
	} {
		if info := parseLines(t, bgLaunch, bgAccepted, bgStop, carrier); info.BackgroundActive {
			t.Errorf("%s: a `stopped` command still holds the session `working` (#884)", name)
		}
	}
}

// When several were unfinished, Claude Code reports them in **one** notification:
// a list of `<task-id>`s, no `<tool-use-id>`, and a summary that names only the
// first twenty ("63 background shell command tasks didn't finish… First 20 task
// ids: …"). It is Claude Code declaring the previous process's background work
// dead, so it closes every launch still open when it lands — the ones it could
// not name included.
const (
	orphanSecondLaunch  = `{"type":"assistant","message":{"id":"m3","content":[{"type":"tool_use","id":"toolu_mon","name":"Monitor","input":{"command":"tail -f /tmp/example.log","persistent":true}}]}}`
	orphanSecondStarted = `{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"toolu_mon","content":"Monitor started (task bmon12345, persistent — runs until TaskStop or session end)."}]}}`
	// Names the Bash only: the Monitor is past the truncation.
	orphanSummary = `{"type":"user","message":{"content":"<task-notification>\n<task-id>bq7x1a2c3</task-id>\n` +
		`<task-id>__orphan_summary__:shell</task-id>\n<status>stopped</status>\n` +
		`<summary>2 background shell command tasks didn't finish before the previous session ended. First 1 task ids: bq7x1a2c3.</summary>\n` +
		`<note>No completion record was found for them in the previous session. They have been marked stopped.</note>\n</task-notification>"}}`
)

func TestAnOrphanSummaryClosesEveryLaunchStillOpen(t *testing.T) {
	info := parseLines(t, bgLaunch, bgAccepted, orphanSecondLaunch, orphanSecondStarted, bgStop, orphanSummary)
	if info.BackgroundActive {
		t.Error("the resumed session was told its previous background work is dead and still reads `working` — " +
			"the summary carries no <tool-use-id> and names only the first twenty tasks (#884)")
	}
	if info.BackgroundLaunches != 2 {
		t.Errorf("launches = %d, want 2 — a closed launch stays in the denominator", info.BackgroundLaunches)
	}
}

// What the new process launches after the summary is not part of what it declared
// dead.
func TestAnOrphanSummaryLeavesLaterLaunchesOpen(t *testing.T) {
	info := parseLines(t, bgLaunch, bgAccepted, bgStop, orphanSummary, orphanSecondLaunch, orphanSecondStarted)
	if !info.BackgroundActive {
		t.Error("a Monitor started after the summary was closed by it")
	}
}

// A persistent Monitor that ran out its time reports it as an event — no
// `<status>`, no `<tool-use-id>`, only its task id. Both wordings in the local
// corpus close it; the task id reaches the launch through the pairing #842 built.
func TestAnExpiredMonitorClosesItsLaunch(t *testing.T) {
	for _, event := range []string{
		`[Monitor expired after 30m with no events delivered. Re-arm it if you still need the watch.]`,
		`[Monitor expired after 30m with 2 events delivered. Re-arm it if you still need the watch.]`,
		`[Monitor timed out — re-arm if needed.]`,
	} {
		if info := parseLines(t, orphanSecondLaunch, orphanSecondStarted, monitorEvent(event)); info.BackgroundActive {
			t.Errorf("%q: the Monitor is over and still holds the session `working` (#884)", event)
		}
	}
}

// An ordinary event is the Monitor doing its job, not ending.
func TestAMonitorEventLeavesItsLaunchOpen(t *testing.T) {
	if info := parseLines(t, orphanSecondLaunch, orphanSecondStarted, monitorEvent("build finished: 3 warnings")); !info.BackgroundActive {
		t.Error("an ordinary Monitor event closed the Monitor")
	}
}

func monitorEvent(event string) string {
	return `{"type":"user","message":{"content":"<task-notification>\n<task-id>bmon12345</task-id>\n` +
		`<summary>Monitor event: \"tail the log\"</summary>\n<event>` + event + `</event>\n</task-notification>"}}`
}
