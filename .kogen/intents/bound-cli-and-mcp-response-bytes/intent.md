# Bound default CLI and MCP list sizes

Slug: bound-cli-and-mcp-response-bytes
Model: not applicable — the change only limits what a read command prints
Acceptance:
- .kogen/intents/bound-cli-and-mcp-response-bytes/acceptance.feature
- features/steps/bound-cli-and-mcp-response-bytes__steps.js

Cap default rel fleet, rel job list, and rel sessions find outputs to compact summaries of at most 4 KB (~1,000 tokens), keeping --full for complete output. The MCP forms of these lists get the same bound. The 16 KB fleet bound is replaced. Row and snippet previews in default output may be shortened further so that more rows fit. The existing expectation of exactly 20 default rows from sessions find is replaced by the byte bound.

## Decisions
- Cap default rel fleet, rel job list, and rel sessions find outputs to compact summaries of at most 4 KB (~1,000 tokens), keeping --full for complete output: every default form (text, --jsonl, and --json where the command has it) writes at most 4096 bytes to stdout (decision: D1, round 1) (evidence: runner/fleet.go; cmd/rel/main.go; cmd/rel/sessions_cmd.go) (source: request)
- An explicit --limit, including --limit 0, is not byte capped and prints what it prints today (decision: D2, round 1) (constraint: Remote job polling output must stay complete) (evidence: runner/remote.go; cmd/rel/bound_output_test.go; cmd/rel/sessions_find_bound_test.go) (source: request)
- The MCP lists relajo_fleet, relajo_status without ids and relajo_sessions without a limit argument answer in at most 4096 bytes; relajo_status with ids, relajo_sessions with an explicit limit, rel job wait and rel sessions list are unchanged (decision: D3, round 1) (evidence: runner/mcp_tools.go) (assumption: The caller should confirm that these three MCP answers are the MCP lists meant) (source: request)
- What does not fit is left out and announced: list rows are kept in today's order and cut from the end with a showing N of M notice; job list --json stays a JSON array and puts the notice on stderr; fleet prefers active jobs, keeps the local host and keeps tier names while they fit, may drop tier details and whole records, and points to --full (decision: D4, round 1) (evidence: runner/fleet.go; cmd/rel/main.go; cmd/rel/sessions_cmd.go) (assumption: The caller should confirm that a shorter row count than 20 is acceptable) (source: request)
- The rel --jsonl fleet --local probe sent to other machines gets the same cap, so an aggregated fleet can receive fewer nodes from a remote machine than today (decision: D5, round 1) (evidence: runner/fleet.go; runner/remote.go) (assumption: The caller should confirm that a shorter remote tree is acceptable) (source: request)

## Source comparison
- addressed: "Cap default rel fleet, rel job list, and rel sessions find outputs" and "at most 4 KB (~1,000 tokens)" are D1 and the first three scenarios.
- addressed: "compact summaries" is D4; "keeping --full for complete output" is checked in the first three scenarios.
- addressed: the heading "Bound default CLI and MCP list sizes" is D3 and the fourth scenario.

## Tests
- Default fleet forms fit 4096 bytes, stay a usable summary, and --full is complete: Default fleet output scenario (scenario)
- Fleet prefers active jobs over ended ones when cutting: TestFleetSnapshotBoundAndFull in runner/fleet_bound_test.go (existing)
- Default job list forms fit 4096 bytes while --limit and --full stay complete: Default job list output scenario (scenario)
- Default sessions find fits 4096 bytes with a matching shown count, replacing the 20-row and 16 KB expectations: update TestSessionsFindDefaultsToBoundedOutputAndSupportsLimitAndFull in cmd/rel/sessions_find_bound_test.go (integration)
- Default MCP list answers fit 4096 bytes and an explicit limit is honoured: Default MCP list answers scenario (scenario)
- none: no growth scenario is needed because the cap only drops and shortens rows after the existing reads and adds no data-store or external call per record

## Feasibility
- none
