# Close handoffs when the receiver replies

Slug: auto-close-handoff-and-notify-on-reply
Model: .kogen/intents/auto-close-handoff-and-notify-on-reply/model.qnt invariants=safety seed=1 samples=500 steps=10
Acceptance:
- .kogen/intents/auto-close-handoff-and-notify-on-reply/acceptance.feature
- features/steps/auto-close-handoff-and-notify-on-reply__steps.js

When the receiver of an open `--then-notify` (or `notify-me`) handoff sends a reply message back to the original requester, Relajo marks that handoff completed and sends the reply notification, with wake enabled, to the requester, so handoffs do not remain stuck open. `rel message handoff done <id>` keeps working as it does now. No new command, flag or tool argument is added, and the output of `rel message send` and `relajo_message` keeps its form.

Update the README sentence about `notify-me` and `rel message handoff done`, and add a scenario for the reply to `spec/features/session_handoffs.feature`.

## Decisions
- A reply is an ordinary message (`rel message send` or `relajo_message`, with or without wake) from an open handoff's receiver to the session that sent the tracked message, each matched through its recorded continuation lineage; a `--needs-owner` message, a `handoff_done` envelope, a message to or from any other session, and a handoff with no recorded sender do not close a handoff (decision: D1, round 1) (evidence: runner/handoffs.go) (source: request)
- One reply closes every open handoff it answers, records the reply as each one's result message and wakes the requester with the reply itself, once, with no separate completion envelope to the requester (decision: D2, round 1) (assumption: one reply answers all open handoffs between the same two sessions, and the reply is the requester's notification) (source: request)
- When the then-notify session is not the requester, the requester is woken with the reply and the then-notify session still gets the existing completion envelope with wake (decision: D3, round 1) (evidence: cmd/rel/main.go; runner/handoffs.go) (assumption: a third then-notify session must still hear that the handoff completed) (source: request)
- A handoff is closed only after its reply was sent and the wake did not return an error, so a failed send leaves it open as `rel message handoff done` does (decision: D5, round 1) (evidence: runner/handoffs.go) (source: request)
- A reply that closes a handoff is not cut off by the MCP tool timeout when it is sent through `relajo_message` without `wake` (decision: D6, round 1) (evidence: runner/mcp.go) (revises: D4 because the request needs only the reply's wake to complete, and how the timeout is handled for other calls is left to the Build) (source: request)

## Source comparison
- addressed: reply from the receiver of an open handoff back to the requester; see D1.
- addressed: handoff marked completed automatically; see D2 and the first scenario.
- addressed: reply notification with wake enabled to the requester; see D2, D3 and D6.
- addressed: handoffs do not remain stuck open; both scenarios.

## Tests
- A reply from the receiver closes every handoff it answers and wakes the requester once: add a case to runner/handoffs_test.go (integration)
- A reply through relajo_message without wake is not cut off by the tool timeout: add a case to runner/mcp_message_test.go (integration)
- Owner requests, unrelated messages and handoff_done envelopes leave a handoff open: add cases to runner/handoffs_test.go (integration)
- A third then-notify session still gets the completion envelope: add a case to runner/handoffs_test.go (integration)
- A reply from or to a continuation session closes the handoff: add a case to runner/handoffs_test.go (integration)
- Completing a handoff by command is unchanged: cmd/rel/handoffs_cli_test.go (existing)

## Feasibility
- The Quint model's two tests pass and 500 samples find no violation of safety. (probe 1: exit 0, 0.1 s)
