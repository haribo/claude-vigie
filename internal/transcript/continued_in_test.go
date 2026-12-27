package transcript

import "testing"

// #890. Two sessions of one fleet each showed twice on the board. Both had been
// moved to the background: Claude Code carried the conversation on under a new
// session id, in another process, and wrote one line into the old transcript
// saying so. Nothing read it, and the old row went on repeating the status it had
// at the hand-off for as long as the terminal it was started in stayed open
// (docs/design/session-lineage.md § 5).
//
// The shapes are the observed ones (Claude Code 2.1.352) — `continued-in` is four
// keys and nothing else. The ids and the prose are placeholders (ADR-0016).
const (
	handedOffTurn = `{"type":"assistant","sessionId":"s-old","timestamp":"2026-09-15T12:00:00.000Z","message":{"id":"m1","stop_reason":"end_turn","usage":{"output_tokens":5}}}`
	continuedIn   = `{"type":"continued-in","timestamp":"2026-09-15T12:03:07.944Z","sessionId":"s-old","continuedInSessionId":"s-new"}`
)

func TestAContinuedSessionNamesItsSuccessor(t *testing.T) {
	info := parseLines(t, handedOffTurn, continuedIn)
	if info.ContinuedIn != "s-new" {
		t.Errorf("ContinuedIn = %q, want s-new — Claude Code said where the session went and it was not read (#890)", info.ContinuedIn)
	}
	// The hand-off is the last thing the session did, and it is dated: SEEN and
	// the end time must rest on it rather than on the turn before.
	if info.LastActivity != "2026-09-15T12:03:07.944Z" {
		t.Errorf("LastActivity = %q, want the hand-off instant", info.LastActivity)
	}
}

// Claude Code goes on appending metadata to a transcript it has handed off. Two of
// the four continued transcripts in the local corpus carry such lines after the
// statement, so a rule keyed on "the last line" would have missed half of what
// was observed. None of them is an exchange, and none is dated.
func TestMetadataAfterTheHandOffLeavesTheSessionContinued(t *testing.T) {
	trailing := []string{
		`{"type":"last-prompt","sessionId":"s-old","lastPrompt":"placeholder","leafUuid":"u1"}`,
		`{"type":"cost-state","sessionId":"s-old","totalCostUSD":0}`,
		`{"type":"artifact-comment-monitor","sessionId":"s-old"}`,
	}
	lines := append([]string{handedOffTurn, continuedIn}, trailing...)
	if info := parseLines(t, lines...); info.ContinuedIn != "s-new" {
		t.Errorf("ContinuedIn = %q after trailing metadata, want s-new — "+
			"the bookkeeping Claude Code appends afterwards is not the session resuming (#890)", info.ContinuedIn)
	}
}

// An exchange after the statement means the session is live again, and it stops
// being over — the way a later line clears every other state read from a
// transcript. Whether Claude Code ever resumes a handed-off id is unobserved, and
// nothing short of an exchange reopens one: that limit is the design's, stated in
// docs/design/session-lineage.md § 5.
func TestAnExchangeAfterTheHandOffReopensTheSession(t *testing.T) {
	for name, exchange := range map[string]string{
		"a prompt": `{"type":"user","sessionId":"s-old","timestamp":"2026-09-15T13:00:00.000Z","message":{"role":"user","content":"placeholder"}}`,
		"a turn":   `{"type":"assistant","sessionId":"s-old","timestamp":"2026-09-15T13:00:00.000Z","message":{"id":"m2","stop_reason":"end_turn","usage":{"output_tokens":5}}}`,
	} {
		if info := parseLines(t, handedOffTurn, continuedIn, exchange); info.ContinuedIn != "" {
			t.Errorf("%s after the hand-off: ContinuedIn = %q, want empty — a session written to again is not over", name, info.ContinuedIn)
		}
	}
}

// A statement that names nobody says nothing. Ending a session on it would be
// vigie deciding, not Claude Code saying.
func TestAContinuationNamingNoSuccessorEndsNothing(t *testing.T) {
	unnamed := `{"type":"continued-in","timestamp":"2026-09-15T12:03:07.944Z","sessionId":"s-old"}`
	if info := parseLines(t, handedOffTurn, unnamed); info.ContinuedIn != "" {
		t.Errorf("ContinuedIn = %q, want empty", info.ContinuedIn)
	}
}
