# Session status — Design Specification

**Status:** Accepted.

Source of truth for what a session's **status** means in vigie and what
makes it change — the user-observable behavior, not the code. Like everything in
vigie, status is **detected**, never operator-set
([ADR-0005](../adr/0005-observe-only.md)).

---

## 1. The eight statuses

Every session shows exactly one status. What each tells the operator:

| Status     | Meaning                                                                 |
| ---------- | ---------------------------------------------------------------------- |
| `working`  | Claude is actively producing — a turn is running.                       |
| `thinking` | Claude is reasoning inside a turn — extended thinking, before it outputs text or a tool call. A sub-state of an active turn. |
| `compacting` | Claude is **summarizing its context** to free space — a ~90–170 s silent sub-state of an active turn. Opened by the `PreCompact` hook, closed by the transcript's `compact_boundary` ([ADR-0008](../adr/0008-compacting-status.md), #342). |
| `waiting`  | Claude has stopped and is **waiting on the human** (a prompt or permission). |
| `idle`     | The session is open and alive but between turns — nobody is acting.     |
| `error`    | The session hit a live Claude API error (500 / 529 / 429). Transient — clears when it recovers. The HTTP code is a DETAIL refinement, not part of the status (§ 2, #584). |
| `stale`    | No recent report **and the machine has no watcher**, so the true state is unknown. Shown (grey, dotted `◌`) instead of a false `ended`: *no news* ≠ *dead*. Resolves once a watcher runs there (#284/#285). |
| `ended`    | The session is over (closed, its process is gone, or the conversation went on under another session — § 2). Its **end time** is when vigie last saw it, not when it stopped — see below. |

`waiting` and `error` are the two statuses that call the operator, and a session can raise a call of its own on top of any status ([ADR-0010](../adr/0010-session-raised-operator-call.md)). `waiting`
means *the operator is the blocker*; `error` means *the platform is
stuck*. Both are what the dashboard exists to surface — the sessions that need a
human right now.

---

## 1bis. What a status colour says

Every status is drawn as a coloured pill in both clients. **A status colour states
how much attention the session requires, and nothing else.**

The colours were picked one at a time, as each status was added, and the rule
above was never written — so three of them spent three vivid, unrelated hues on
three ways of saying *running, leave it alone*. In front of twenty sessions the
operator could not answer the one question they opened vigie for by looking; they
had to read every label. Colour did no sorting (#654).

Four families, four colours:

| Family | Statuses | Light | Dark |
| --- | --- | --- | --- |
| **Running** — nothing to do | `working`, `thinking`, `compacting` | `#16a34a` | `#4ade80` |
| **Calling** — it needs a human | `waiting` | `#b45309` | `#fbbf24` |
| | `error` | `#dc2626` | `#f87171` |
| **At rest** — between turns | `idle` | `#2563eb` | `#60a5fa` |
| **Over** — nothing more will happen | `stale`, `ended` | `#94a3b8` | `#64748b` |

The calling family keeps two colours because they are two different asks: answer
a prompt, look at an outage. It carried a third for `stalled`, which
[ADR-0012](../adr/0012-retire-the-stalled-status.md) removed. The other families
ask for nothing, so they need no distinction between their members.

**The end time says when vigie last saw the session, not when it stopped.** It
cannot say more: a session reaches `ended` either because Claude Code announced
it, or because it stopped being reported and its machine's watcher is alive. Both
are observations after the fact — the watcher notices a disappearance on its next
pass, not at the instant of death — and both are shown the same way.

The second case used to show a dash. Nothing is written on that path, so nothing
stamped a time (#739 covered the first, #792 the second). What it shows now is the
last report the daemon received about the session.

**SEEN does not answer in its place**, which is why the field exists at all. SEEN
carries the report's own timestamp, and a watch report timestamps the transcript's
last *activity* — so a session quiet for three hours before it was killed reads
`3h` there: when it last worked, not when it stopped being alive. On a live fleet
a session reported every two seconds showed a SEEN of nineteen minutes. The two
columns answer different questions, and on this path they diverge by exactly the
idle time that preceded the end.

**`stale` and `ended` share the grey deliberately.** Under the rule they are one
family. Telling them apart is a *second* reading and is carried by shape — `◌`
against `●` — which is what § 1 already asked for. A second grey separates
nothing at a glance and costs the rule its meaning.

**The pulse belongs to the calling family and stays there.** It runs on the state
pill for a degraded chain ([sessions-chrome.md](sessions-chrome.md) § 6); on a
status it would mean *this one is asking*. Extending it to a running status would
make the calm side of the board shout.

### The label is the redundancy, colour is the accelerator

The green-versus-warm axis carries the whole rule, and that is the most common
colour deficiency there is. The status pill nevertheless carries no shape of its
own, and that is deliberate: **the status is written out beside the dot**, in the
terminal and in the browser alike. Nothing here is knowable by colour only.

An operator who cannot separate the hues reads the words — which is what everyone
did before this rule existed. They lose the acceleration, not the answer. Giving
eight statuses eight shapes would slow the column down for everyone in order to
speed it up for some.

This is the opposite call from the state pill, which encodes its level in shape as
well as colour ([sessions-chrome.md](sessions-chrome.md) § 3) — because that pill
has no label beside it. The difference is the label, not the audience.

---

## 2. Two sources decide status

A session's status is fed by two independent observers. Neither is authoritative
alone; the server reconciles them (§ 3).

**Hooks — precise, event-driven.** Claude Code fires lifecycle hooks that report
a status the moment it changes:

| Hook event         | Status it sets                          |
| ------------------ | --------------------------------------- |
| `SessionStart`     | `idle` if the session was unknown, or if it was `ended` (a resume — see below); otherwise it changes nothing |
| `UserPromptSubmit` | `working`                               |
| `Notification`     | `waiting` on `permission_prompt` (a human must decide); `idle` on `idle_prompt` (finished, awaiting the next prompt) — split by the payload's `notification_type` |
| `Stop`             | `idle`                                  |
| `SessionEnd`       | `ended`                                 |

**A `SessionStart` on an `ended` session reopens it**, clearing the end time with
it. `claude --resume` keeps the session id, so the same row comes back; the event
is the only signal that says the session is not over, and treating it as
"changes nothing" left the board announcing an end that had already been undone —
until the operator typed something, which is a correction the board should not
need (#664).

The rule stays narrow: for every *live* status, `SessionStart` still says a
session exists rather than what it is doing, and changes nothing. `ended` is the
one value the event contradicts.

`waiting` is a *semantic* state — Claude asked a question — and it leaves no
trace in the transcript, so **nothing can infer it from transcript activity**. A
hook is told, and the registry below is told. Neither is a guess, which is what
§ 3 turns on.

**The watcher — coverage, poll-derived.** A background watcher scans local
transcripts every few seconds and reports a status for every recent session,
including ones the hooks never covered (already-open sessions, or a machine where
hooks aren't installed). It derives status from three signals — Claude Code's own
**session registry**, whether the session's **process is alive**, and whether its
**transcript is changing**.

**The watcher answers in five steps, in this order.** The first that applies wins.
Every question about why a session shows what it shows is answered by finding
which step it stopped at:

1. **The registry lists it, and its process is gone** → `ended`. A confidently
   dead process, never a `/proc` that merely could not be read
   ([ADR-0013](../adr/0013-only-claude-code-may-report.md) is about who may
   report; #663 is about this distinction).
2. **Its transcript says Claude Code continued it in another session, and holds
   no exchange since** → `ended`, whether or not the registry still lists it. A
   session moved to the background goes on under a new id in another process,
   while the old process stays alive on a registry record nothing rewrites: read
   at step 3, that record repeats the status of the hand-off for good
   ([session-lineage.md](session-lineage.md) § 5, #890).
3. **The registry lists it** → the registry's own status decides (below).
4. **It left the registry, replaced in place on the same process** — the `/clear`
   case → `ended` (#367).
5. **Otherwise** → the transcript heuristic (below).

**Then, whichever step answered, the transcript refinements run.** They never
change a step's verdict into a different session state; they add what only the
transcript can see: `thinking`, `compacting`, `interrupted`, a subagent still
running, and a command still outstanding. This section used to say the heuristic
"is not consulted at all" on the registry path, which was false — and it cost
#661, where a build reported by the registry as `shell` was passed to the tool
rule and came back as a hung tool.

**The registry wins where it covers the session** (#254). Claude Code maintains
it for its live sessions, so it states what the transcript can only be read for:

- `busy` → `working`; `shell` → `working`; `idle` → `idle`; `waiting` → `waiting`, carrying
  its `waitingFor` reason into DETAIL. An unrecognised value degrades to `idle`: a
  live session is never a false `ended`. The enum is closed
  ([ADR-0008](../adr/0008-compacting-status.md));
- **`shell` means a shell is running for Claude, and that is `working`.** It was
  read the other way until #851 — as the operator dropping to a `!` prompt, alive
  and producing nothing (#255, #280) — and measurement on real sessions inverts
  that reading: driven through a pty on v2.1.267, an operator at a `!` prompt
  running `sleep 90` reports **`busy`** throughout, while a `Monitor` running the
  same command reports **`shell`**. The word marks Claude's own shell, not the
  operator's.

  **It closes itself.** The registry enters `shell` when the command starts and
  leaves it when the command ends — measured at t=101 s for a 90 s command — so
  nothing is inferred to end it and no `working` can latch
  ([ADR-0017](../adr/0017-a-shell-is-work.md), ADR-0015).

  DETAIL still carries the word (#280), but only as the fallback: when the
  transcript has something better — which tool is running, or that the work is a
  backgrounded command — that wins, because it is more use to the operator (#661,
  #748);
- the registry's `{PID, procStart}` says the backing process is gone → `ended`.

**The transcript heuristic covers the rest** — a session the registry does not
list, typically an older Claude Code:

- process gone → `ended` (reliable even on a hard kill);
- process alive but running a **newer** session id (same `{PID, procStart}`, a
  different id now in the registry) → `ended` for the old id: the session was
  superseded in place, typically by `/clear`. Without this the old transcript,
  still fresh and backed by the reused process, would linger as a ghost `idle`
  row (see [session-lineage.md](session-lineage.md), #367);
- transcript written just now, or the last turn stopped mid-tool-call and a tool
  may still be running → `working`;
- process alive but quiet → `idle`, for any idle duration (a long idle session
  is not "gone");
- no process mapping and quiet → `ended` (presumed closed — a live session would
  have registered a mapping);
- last assistant line is an API error (`isApiErrorMessage` in the transcript) →
  `error`, carrying the HTTP code; a later non-error line clears it;
- last assistant block is a `thinking` block → `thinking` (reasoning before any
  text/tool output); a later text/tool line clears it. A heuristic: at rest a
  finished turn ends with text/tool, so this reads true only mid-turn.

  **A turn the operator killed is excluded.** Both signals survive an interrupt —
  the last block Claude wrote *was* a thinking block — and nothing clears the
  thinking one but a new assistant line, which a killed turn never writes. Without
  the exclusion the session reads `thinking` for good, and the `interrupted`
  marker, which attaches only to a resting session, is never seen. Interrupting
  during a long silent reasoning pass is the case the marker exists for (#721).
- a `tool_use` with no matching `tool_result` (paired by id) keeps the session
  `working`: Claude is waiting on that command.

  **A call that starts work outliving it is not held this way, and never
  was.** Claude Code answers it at once — measured across 1079 launches in the
  local corpus, the `tool_result` lands 1.8–3.3 s after the `tool_use`, carrying
  `Command running in background with ID: …`, and not one was still unanswered
  when its turn ended. The pairing therefore resolves while the command is still
  running, the turn reads finished, and a session waiting on a CI watch or a long
  build reported `idle` (#748). This paragraph used to claim the opposite; it
  described a model that predates the immediate answer.

  **The rule is not about Bash, and naming one tool is what made it wrong once.**
  What it covers is a call whose *input declares* that the work outlives it:
  `run_in_background` on a Bash, `persistent` on a `Monitor`. Both are answered at
  once — 1.8–3.3 s and 1.3–2.7 s measured — and both carry on afterwards, so the
  pairing resolves on a session that is still occupied. Keyed on the tool's name
  instead, a persistent `Monitor` opened nothing and a session watching one read
  `idle` while it ran (#834). The key is the declared field, never a list of names:
  a list is what a tool added later falls straight through, which is how `stalled`
  slipped past one in #256.

  The counterpart is part of the rule. A `Monitor` that is **not** persistent
  answers when its condition is met — 0 to 63 s measured — so the ordinary pairing
  above already holds the session, and opening it here as well would be a second
  claim on the same work.

  Such a call is tracked the way an async subagent is: opened at its
  `tool_use`, and closed by the `<task-notification>` naming it.

  **A second thing closes it: a stop the session declared.** When a session stops
  its own background work, Claude Code answers `Successfully stopped task: <id>`
  and emits **no** notification for it — so the only close vigie read never came,
  and the session stayed `working` for the rest of its life with no prompt able to
  clear it (#842). The stop is in the transcript in plain sight; reading it is an
  observation, not a clock, so
  [ADR-0015](../adr/0015-no-timer-decides-what-vigie-cannot-observe.md) is
  untouched.

  Two details carry the rule. The pairing runs through the **task id**, which only
  the launch's own answer names — `Command running in background with ID: …`, or
  `Monitor started (task …` — so it exists nowhere else and has to be built as the
  transcript is read. And the close is decided by the stop's **result**, never by
  the request: a stop that failed leaves the work running, and closing on the ask
  would put a session at rest while its command runs, which is #810's defect one
  signal along. Claude Code emits
  the same notification shape for both, keyed on the same `<tool-use-id>`, so this
  is one rule on a second type rather than a second mechanism. **Four statuses
  close it — `completed`, `failed`, `killed` and `stopped`** (measured: 836 / 87 /
  13 of 936 notifications before `stopped` was read). Treating only `completed` as
  terminal would leave one command in ten open for good.

  **Four more ends are written in the transcript, and each is read (#884).** None
  carries the shape above, and a session holding one stayed `working` across every
  `claude --resume`, since a resumed session keeps its transcript:

  - **A refused launch.** When the permission layer denies a background call, or
    gives no verdict, its answer is an error: the command never started, and no
    notification can follow. The error result closes it.
  - **`stopped`.** Claude Code's status for a background task a resumed session
    found unfinished — "didn't finish before the previous session ended".
  - **An orphan summary.** When several were unfinished, they come in **one**
    notification: a list of `<task-id>`s ending with `__orphan_summary__:shell`,
    status `stopped`, and **no `<tool-use-id>`**. It names at most twenty ("63
    background shell command tasks didn't finish… First 20 task ids"), so it closes
    **every** background launch still open when it lands rather than the ones it
    lists: whatever is open at that point was launched by the process it declares
    gone, and what the new process launches afterwards stays open. The `shell` kind
    covers persistent `Monitor`s as well as backgrounded Bash.
  - **A Monitor that ran out its time.** A persistent `Monitor` reports its end as
    an `<event>` — `[Monitor expired after 30m with … delivered. Re-arm it …]` or
    `[Monitor timed out — re-arm if needed.]` — with no `<status>` and only its
    `<task-id>`, which reaches the launch through the task-id pairing above. An
    ordinary event is the Monitor working, and closes nothing.

  Each is an observation Claude Code wrote, not a clock, so ADR-0015 is untouched.

  **The notification is delivered two ways, and both count.** If the command ends
  while the session is at rest, it arrives as a `user` line. If it ends **while a
  turn is still running** — the normal case for something launched to outlive the
  turn — Claude Code queues it: the same text arrives on an `attachment` line as a
  `queued_command` with `commandMode: "task-notification"`. Reading only the first
  left 114 of 789 launches with their close ignored, and one session in five on the
  board carrying a `working` that would never correct itself (#818). An attachment
  is **not** a prompt and closes no turn: it is Claude Code queueing its own
  message mid-turn, so treating it as a prompt would retire a foreground command
  still running. The `queue-operation` lines around it repeat the same text and are
  deliberately left unread, so one notification is one close.

  **No liveness cap, deliberately.** A notification is genuinely lost about one time
  in four hundred (2 of 866 launches; see below for what that costs per *session*,
  which is the figure that matters), and
  the obvious guard is the subagents' 30-minute window. It is the wrong guard here
  twice over. It keys on transcript *silence*, and silence is what a background
  command produces by definition — so it would release exactly the sessions this
  rule exists to catch. And a duration cap decides from a timer that a command has
  stopped, which is the claim [ADR-0012](../adr/0012-retire-the-stalled-status.md)
  removed `stalled` for: vigie can see that a command was launched and not that it
  is over. A shell that runs for two days is a session working for two days.

  **Nothing else closes it — not even the operator's next prompt.** #748 kept that
  as the fallback for a command that never reports, and it was itself the defect:
  babysitting a command is precisely when the operator queues the follow-up ("when
  the CI is done, do X"), so the prompt is *because* of the command, and closing
  on it put the session at rest while it ran (#810). A prompt proves the session
  moved on, which is true of a turn's own tool calls and false of something built
  to outlive the turn.

  So a lost notification leaves the session reading `working` until the session
  itself ends. **What that costs depends on what it is counted against, and only
  one of the two answers used to be written here:** per launch, and per session
  among those that launch any. A launch is not what an operator looks at; a row is,
  so the second figure is the one this paragraph is really about (#835). On the
  local corpus of 2026-12-21 (`just residual`) both are **zero** — 0 of 5928
  launches, 0 of 27 sessions — against 46 launches and **6 sessions in 27** before
  #884 read the four ends above. Zero on one machine on one day is not a claim that
  no notification is ever lost; it is the figure to beat.
  Being open is not proof the signal was lost, either — the work may still be
  running, which since #834 is the normal case for a persistent `Monitor`.

  This paragraph said *one in eight* until #818: that figure was measured through
  the blind spot above, so a notification vigie never looked at was counted as one
  Claude Code never sent. Nine tenths of the price stated here was a defect, and the
  figure that replaced it went out of date within days — which is why every number
  here now carries its corpus and its date, and none is carried forward.
  That is accepted, not mitigated
  ([ADR-0015](../adr/0015-no-timer-decides-what-vigie-cannot-observe.md)), and it
  is tolerable for three reasons that would each have to be checked again if they
  stopped holding: it is bounded by the session, since a process found gone reads
  `ended` before these refinements are consulted — and a resumed session, which
  keeps its transcript, is told by Claude Code which background work its previous
  process left behind, which is what closes it then (#884); it runs in the safe direction,
  a session wrongly shown busy costing a missed opportunity where one wrongly
  shown at rest costs an interruption; and `working` is not an attention state, so
  a latched session never calls the operator.

  **How long it has been waiting is shown, not judged.** The transcript freezes on
  the `tool_use` line while a command runs, so the SEEN column counts from exactly
  that moment, and DETAIL names the tool. The row reads `● working · 12m · Bash:
  run the e2e suite`, and the operator — who asked for the command — knows whether
  twelve minutes is normal for it.

  This replaced a `stalled` status that claimed the turn was *parked on a hung
  tool*. vigie had no grounds for the claim: the pairing proves a call is
  outstanding, never that it is hung, and the verdict came from a timer over a
  duration nothing here can interpret. An hour-long test suite was announced as a
  fault. Removed by [ADR-0012](../adr/0012-retire-the-stalled-status.md), which
  records what is lost with it.

  **The pairing is scoped to the turn: a real user prompt closes every older
  unresolved `tool_use` — and every subagent and backgrounded command still in
  flight (#662, #748).** They are the same rule on three types. An async subagent is closed by a
  `<task-notification>` naming its launch, and when that never arrives the
  session read `working` at every pause for the rest of the transcript; the
  30-minute liveness cap bounds it only against silence, which a session the
  operator keeps using never reaches. A line carrying a notification is not a
  prompt for this purpose, however much it looks like one: treating it as one
  would retire the siblings of the agent it announces. A result that never arrives — Claude Code killed while
  a tool was in flight — otherwise pins the session to `working` for the rest of
  its life, at every pause between turns, and no operator action can clear it
  (vigie is observe-only, [ADR-0005](../adr/0005-observe-only.md)). A prompt is
  proof the session moved on, so a tool call from before it cannot be what the
  current turn is waiting on. Only a prompt the *operator* typed counts: Claude
  Code injects `user` lines of its own for system reminders, skill preambles and
  the "Continue from where you left off." resume, and marks them `isMeta` — those
  land in the middle of a live tool call and must not close it (#483).

The watcher can see `working`, `thinking`, `compacting`, `idle`,
`ended`, `error` — and `waiting`, but only where the registry states it. What it
**cannot** do is *infer* `waiting`: to the watcher a permission prompt and a
running tool are the same frozen transcript, which is the whole subject of § 3.
`compacting` is the one it does not derive alone: the `PreCompact` hook opens it
and the watcher closes it from the transcript's `compact_boundary`
([ADR-0008](../adr/0008-compacting-status.md)).

**DETAIL refinements (no status change).** A few signals annotate the activity
column without touching the base status — a lighter touch than a full status when
the state itself is unchanged:

- a `shell` registry status sets DETAIL to `shell` when the transcript has nothing
  more precise to say; the status itself is `working`, decided by the mapping
  above rather than by this column (#280, #851);
- a synthetic `[Request interrupted by user]` / `[Request interrupted by user for
  tool use]` `user` line — the last non-system message — keeps the base `idle`
  but sets DETAIL to `interrupted`, so a turn the operator killed mid-flight is
  distinguishable from one that finished cleanly. It clears with no timer: the
  next real user prompt or assistant message replaces it (#351). The synthetic
  line carries its `content` as a block array, where a typed prompt is a plain
  string, so a user typing that literal text does not false-positive;
- the **HTTP code of a live API error** keeps the status `error` and sets DETAIL
  to the named code — `529 Overloaded`, or the bare number when it is not one the
  client names. It used to be appended inside the status cell (`● error 529`),
  which made `error` the only status carrying a refinement in its own cell; it
  now follows the same rule as the two above (#584).

**DETAIL has one occupant, so it has an order.** The watcher writes the current
activity there, and two refinements can want the cell at once. The precedence is
stated rather than left to whichever branch runs first:

**a raised call > an API error > the activity.**

A call is why the row is blinking ([ADR-0010](../adr/0010-session-raised-operator-call.md), #389)
and outranks everything. An API error outranks the activity because once the API
answers 529 the tool that ran last is of no interest, and the code is the only
thing separating an outage from throttling.

The label is computed when the cell is rendered, never written into DETAIL by the
watcher: DETAIL is persisted and cleared on a status change, so storing the code
there as text would be a second source of truth for what `api_error_status`
already carries.

---

## 3. Reconciliation rules

The two sources can disagree; the server resolves it by **observer authority**,
not a table of status pairs. Each session remembers *which* observer last set
its status (its **source**: `hook` or `watch`).

**The watcher is authoritative for what it can positively observe** — `working`,
`thinking`, `error`, `ended` — and any such *change* wins and becomes watch-owned.
A report that merely **confirms** the current status keeps the current owner: a
confirmation is not a change, so it never transfers ownership away from a hook.

**A hook is authoritative for what only it can see** — that the operator is the
blocker (`waiting`), or that a turn is open while Claude works silently. An `idle`
the watcher *inferred* from a quiet transcript must **not** retract a *hook-owned*
`waiting`, `working`, or `thinking`. A hook `Stop` (→ `idle`) or new activity ends
the turn.

**But an observation beats a deduction, and that outranks the sentence above.**
The watcher reports whether its status was read from something stated — Claude
Code's own session record, a hand-off it wrote into the transcript, or the process
table — rather than deduced from silence. A
*declared* `idle` is Claude Code saying the session is at rest, and it clears a
hook-owned status; a deduced one does not.

The distinction exists because a hook outranks the watcher only while it can
speak. A hook does not post to a daemon already found unreachable — it must not
pay that deadline on every tool call (`unreachable-daemon.md`) — so an outage
swallows the `Stop` that ends the turn, and nothing replays it. The session then
carried a hook-owned `working` with no way to correct it, and the board showed it
busy while it had been waiting for its operator since the outage (#803). The
authority was never the hook's by nature; it was the hook's because it was the one
that had seen something.

**A `waiting` the watcher only *inferred* is cleared once the transcript moves.**
To the watcher, "a tool is running" and "a permission prompt is blocking" look
identical — a turn stopped on a tool call with a frozen transcript. So **any**
status it infers from that silence — `working`, `thinking`, `compacting` — may not
clear a hook `waiting` until the transcript has actually changed past when waiting
was posted (the report's timestamp is the transcript mtime). `error` and `ended`
are positive observations and still win.

The scope is in the heading because it was once only in the body, and the rule
read as covering every watcher report. It does not: a *declared* status clears a
hook `waiting` like it clears any other hook-owned status, under the paragraph
above. The two rules overlapped in silence, and the code implemented one in
`reconcileWatch` and the other in `holdsWaiting` — so a session whose permission
prompt the operator had already answered went on reading `waiting` for as long as
the tool ran, since nothing else reports in that window and the transcript is
frozen by definition (#816).

The distinction is not a technicality here either. Claude Code's registry has a
`waiting` of its own, carrying the question in `waitingFor`, so a declared `busy`
is a statement that the operator is not the blocker — where a deduced `working` is
only the absence of writes.

The rule is stated as a *deny* list, and the code implements it as one: it was
once an allow list naming three statuses, so a status added afterwards fell
through it — a permission prompt then read as a hung tool for the rest of the
session. A status added later is held by default — a late release costs less than
naming the wrong cause (#508).

**The watcher must retract its own stale state.** The key consequence: a `working`
that the *watcher itself* set (a hooks-free session) falls back to `idle` when the
transcript goes quiet — because it is watch-owned, not hook-owned. Without the
source, a blanket "keep working" latches a finished session on `working` forever.

**A session that stops reporting becomes `ended` or `stale`, depending on who
else went quiet.** The watcher re-reports every scan, so a live session is
refreshed constantly. If more than ~60 s pass with no report, the answer turns on
whether that machine's watcher is still beating:

- **its watcher is up** → `ended`. A running watcher would have kept a live
  session fresh, so silence there means the session is genuinely gone. This
  catches what no explicit event covers: the session dropped out of the scan
  window, or its process died without a `SessionEnd`;
- **no watcher heartbeat from that machine** → `stale`. Nothing is observing it,
  so silence says *unobserved*, not *dead*, and an unknown beats a false `ended`
  (§ 1, #284/#285). It resolves by itself once a watcher runs there.

A session already `ended` stays `ended`.

**`error` overrides `working`/`idle`, never `ended`.** A live session that just
hit an API error shows `error`; a closed session stays `ended`, so a stale
transcript never lingers red. `error` is transient by construction — the next
non-error line restores `working`/`idle`, so a recovered retry is not held red.

---

## 4. Why not one source

Hooks are precise but incomplete: they only cover sessions started with the
hooks installed, and a crash can skip `SessionEnd`. The watcher is complete but
coarse: it sees activity and liveness, never intent. Together — hooks for
`waiting` and instant transitions, the watcher for coverage and a liveness
backstop — they cover every session without either being a single point of
failure. The reconciliation rules (§ 3) resolve the overlap in favor of the
more-informed source.

---

## 5. Detection sources & reliability

Not every status is equally trustworthy. What produces each one, and how much to
trust it:

| Status     | Source(s) | Reliability |
| ---------- | --------- | ----------- |
| `working`  | hook `UserPromptSubmit`; watcher (recent transcript writes / a live `tool_use` turn) | **Reliable.** A hook pins it instantly; the watcher covers hooks-free sessions. Held through a quiet turn by authority (§ 3). |
| `waiting`  | hook `Notification`; watcher (Claude Code's session registry) | **Reliable from either, and never inferred.** The hook is instant; the registry is read at the next scan and covers a machine with no hooks installed. What no source does is *derive* it from a quiet transcript — a permission prompt and a running tool look identical there (§ 3). |
| `idle`     | hook `Stop`; watcher (alive + quiet) | **Reliable.** Distinguishing `idle` from `ended` rests on process presence (PID + `/proc`, [ADR-0006](../adr/0006-session-presence-via-proc.md)). |
| `ended`    | hook `SessionEnd`; watcher (dead process, a session replaced by another — § 2, steps 2 and 4 — or no mapping + quiet); server (no report for ~60 s **on a machine whose watcher is still beating**) | **Reliable** for a hooked end, a dead process or a replaced session; a **heuristic** for a hooks-free session that simply went quiet. |
| `stale`    | server (no report for ~60 s and no watcher heartbeat from that machine) | **Reliable as an admission, not as a diagnosis.** It says only that nothing is observing the machine — the session may be alive, finished, or gone. That is the point: an unknown beats a false `ended` (§ 1, #284/#285). |
| `error`    | watcher (`isApiErrorMessage` in the transcript) | **Reliable signal, sampled.** The flag is unambiguous, but surfaced only at the next scan, not instantly (Claude Code has no error hook). |
| `thinking` | watcher only (last content block is a `thinking` block) | **Best-effort heuristic.** No hook signals reasoning; it is inferred from the transcript, sampled every ~2 s, invisible in a hooks-only deployment, and can briefly mis-read when a `tool_use` block follows the thinking block. |
| `compacting` | hook `PreCompact` opens it; watcher closes it on `compact_boundary` | **Reliable at both ends, sampled at the close.** The open is a hook, so it is instant; the close is read from the transcript at the next scan. Invisible in a hooks-only deployment, since nothing would close it. |

**Decision on `thinking` (#207): kept, as an explicit best-effort refinement.**
Dropping it would lose a genuine, if imperfect, signal; hardening it to real-time
is impossible without a Claude Code "thinking" hook, which does not exist. It is
therefore documented here as best-effort and only ever *refines* an active turn
(`working`/`idle`) — never `waiting`, `error`, or `ended` — so a wrong guess is
always a near-miss, not a misleading state.

---

## Appendix — doc conventions

`docs/design/` = the *what* (user-observable); `docs/adr/` = decisions with
rationale; code = the *how*. Docs never paraphrase code. Adding/modifying design
docs requires explicit consent — propose first.
