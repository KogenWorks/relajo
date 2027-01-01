# Add wake and notify-me to relajo_message

Slug: add-wake-and-notify-to-relajo-message
Model: not applicable — the tool passes two flags to existing message delivery and handoff behaviour and adds no state
Acceptance:
- .kogen/intents/add-wake-and-notify-to-relajo-message/acceptance.feature
- features/steps/add-wake-and-notify-to-relajo-message__steps.js

The `relajo_message` MCP tool gains optional `wake` and `notify-me` parameters, so an agent can wake an idle target session and ask for a reply notification back to itself. Both reuse the existing `SendPeerMessage` behaviour behind `rel message send --wake` and `--then-notify`. The CLI, wake transports, handoff completion and the way the calling session is detected stay unchanged. Add one sentence about the two parameters to the Workers section of `README.md`. Keep the tool description unchanged.

## Decisions
- `relajo_message` takes two optional booleans, `wake` and `notify-me`, spelled as the request spells them; a call that omits them or sends false behaves as before. (decision: D1, round 1) (evidence: runner/mcp_tools.go) (source: request)
- `notify-me` does what `--then-notify <calling session>` does: it opens a handoff back to the `RELAJO_SESSION` caller, adds a `handoff=<id>` line to the result, and the caller is notified when the handoff is marked done with `rel message handoff done <id>`. (decision: D3, round 1) (evidence: runner/handoffs.go; cmd/rel/main.go; cmd/rel/handoffs_cmd.go) (source: request)
- `notify-me` true without a calling session is refused before anything is sent, with an error that names `RELAJO_SESSION`. (decision: D4, round 1) (evidence: runner/mcp_tools.go; runner/handoffs.go) (source: request)
- `wake` wakes the target the way `rel message send --wake` does, and the `--tool-timeout` limit does not cut off the woken turn or report the call as timed out. (decision: D5, round 1) (evidence: runner/mcp.go; runner/serve.go) (revises: D2 because the request does not settle whether the call waits for the woken turn, so only the outcome is required) (source: request)

## Source comparison
- "Expose optional wake and notify-me parameters on the relajo_message MCP tool": addressed by D1 and the scenario "The tool offers wake and notify-me".
- "wake idle target sessions": addressed by D5 and the wake scenario.
- "request reply notifications back to themselves directly through MCP": addressed by D3, D4 and the two notify-me scenarios.

## Tests
- `relajo_message` offers optional boolean `wake` and `notify-me`: new table-driven test in runner/mcp_message_test.go over `tools/list` (integration)
- `wake` true resumes an idle target, and an omitted `wake` launches nothing: runner/mcp_message_test.go with a stub harness (integration)
- A woken turn longer than the tool timeout still finishes and the call does not time out: runner/mcp_message_test.go with a short `ToolTimeout` (integration)
- `notify-me` opens a handoff back to the caller and names it in the result: runner/mcp_message_test.go (integration)
- `notify-me` without a calling session is refused and nothing is sent: runner/mcp_message_test.go (integration)

## Feasibility
- none
