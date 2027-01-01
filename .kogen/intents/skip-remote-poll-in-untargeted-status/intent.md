# Skip remote poll in untargeted status

Slug: skip-remote-poll-in-untargeted-status
Model: not applicable — the change removes a poll from one read path and adds no state
Acceptance:
- .kogen/intents/skip-remote-poll-in-untargeted-status/acceptance.feature
- features/steps/skip-remote-poll-in-untargeted-status__steps.js

The MCP tool `relajo_status`, called without a target job or session ID, answers at once from the locally stored job state and opens no SSH connection. This replaces the poll of remote hosts that the untargeted reply does today. The list of active and recent jobs and its line format stay as they are. Calls with `id` or `ids` are unchanged, as are the CLI commands.

Update the `relajo_status` sentence in `README.md` to say that the untargeted call shows the stored state of remote jobs without SSH.

## Decisions
- When relajo_status is called without a target job or session ID, return cached local status immediately instead of polling remote hosts over SSH. (decision: D1, round 1) (evidence: runner/mcp_tools.go) (source: request)
- A relajo_status call with id or a non-empty ids keeps polling remote hosts as it does now; a call with neither, including an empty ids or only full, is untargeted. (decision: D2, round 1) (evidence: runner/mcp_tools.go) (source: request)
- The untargeted reply has no remote_poll_error lines, also for a job on a host that is not configured, because it attempts no poll. (decision: D3, round 1) (evidence: runner/mcp_tools.go) (source: request)
- Add no argument or setting that makes an untargeted call poll; stored remote job states keep being updated by rel serve and by targeted calls. (decision: D4, round 1) (evidence: runner/serve.go; runner/mcp_tools.go) (assumption: Without a running rel serve, an untargeted reply can show an older remote state until something else polls that host.) (source: request)

## Source comparison
- "called without a target job or session ID": addressed by D1 and D2 and the acceptance scenario.
- "return cached local status immediately instead of polling remote hosts over SSH": addressed by D1, D3 and the acceptance scenario. Nothing is omitted, conflicting or superseded.

## Tests
- An untargeted relajo_status call makes no SSH call and reports the stored state of remote jobs: add a test in `runner` with an SSH runner that records its calls (integration)
- A relajo_status call with id or ids still polls the remote host: cover both in the same `runner` test (integration)

## Feasibility
- none
