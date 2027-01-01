# Spill bulky CLI messages to a ref file

Slug: spill-bulky-cli-messages-to-ref
Model: not applicable — no new state; only a file write at send and the text that message reads print change
Acceptance:
- .kogen/intents/spill-bulky-cli-messages-to-ref/acceptance.feature
- features/steps/spill-bulky-cli-messages-to-ref__steps.js

When `rel message send` sends a large message, the oversized body is spilled to a file reference, so that `rel message list` and `rel message inbox` do not print hundreds of kilobytes inline.

This replaces the current behavior in which `rel message list --full`, `rel message list --limit N` and `rel message inbox` print a bulky body whole. Build also updates the sentences of the Workers section of `README.md` that describe the message spill, `--full`, `--limit` and the inbox.

## Decisions
- rel message send writes a message body over 1500 bytes, the existing spill limit, whole to spilled-messages/<message id>.txt next to the database (decision: D1, round 1) (evidence: runner/spill.go; README.md) (assumption: an oversized message is one over the existing 1500 byte spill limit) (source: request)
- The stored message body stays whole; for a body over 1500 bytes, rel message list --full, rel message list --limit N and rel message inbox, with or without --owner, print the same preview and file path that hooks inject in place of the whole body, and write the file first when it is missing (decision: D2, round 1) (evidence: cmd/rel/main.go; cmd/rel/handoffs_cmd.go; runner/spill.go) (assumption: --full and --limit no longer print a bulky body inline; the whole body is read from the named file) (source: request)
- Default rel message list output is unchanged, with its short previews within 1500 bytes (decision: D3, round 1) (evidence: cmd/rel/main.go; cmd/rel/message_list_cli_test.go) (source: request)
- If the spill file cannot be written, rel message send fails with the error and stores and forwards nothing, and message list and inbox fail with the error instead of printing the whole body (decision: D4, round 1) (evidence: runner/spill.go; runner/handoffs.go) (source: request)
- The send-time spill is in the send path shared with relajo_message and handoff completion messages, and hook and wake delivery keep their current behavior (decision: D5, round 1) (evidence: runner/handoffs.go; runner/mcp_tools.go; runner/wake.go; runner/store.go) (source: request)

## Source comparison
- Spill oversized bodies to a file reference when sending a large message via rel message send: addressed (D1, D4, D5; first and last scenarios).
- message list does not dump bulky bodies inline: addressed (D2, D3; second scenario and the existing default-output test).
- message inbox does not dump bulky bodies inline: addressed (D2; second scenario).

## Tests
- A send of a body over 1500 bytes writes the whole body to its spill file: a new test in cmd/rel/message_list_cli_test.go (integration)
- list --full, list --limit and inbox print a preview and path for a body over 1500 bytes and the whole body at 1500 bytes: a new table test in cmd/rel/message_list_cli_test.go (integration)
- A send whose spill file cannot be written fails and stores nothing: a new test in cmd/rel/message_list_cli_test.go (integration)
- Default list output stays bounded with short previews: TestCLIMessageListBoundsDefaultOutput in cmd/rel/message_list_cli_test.go (existing)
- Hook and wake delivery of bulky messages: the spill tests in runner/messages_test.go (existing)
- none: no collection scaling scenario, because the change adds no data store query or external call per record; the only added work is the one spill file that each oversized message being printed needs

## Feasibility
- none
