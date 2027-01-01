# Enforce token and query budgets in tests

Slug: ci-enforce-token-and-query-budgets
Model: not applicable — the change adds tests and one index, with no stateful behaviour
Acceptance:
- .kogen/intents/ci-enforce-token-and-query-budgets/acceptance.feature
- features/steps/ci-enforce-token-and-query-budgets__steps.js

Add deterministic regression tests, run by `go test ./...`, that fail when a token or query budget is exceeded: MCP schema and instructions byte caps, hook allow 0-byte output, default list byte caps, and indexed SQLite query plans on hot paths. The job-by-session lookup gets the index its budget needs.

## Decisions
- The tests are deterministic and run in go test ./...; MCP instructions are capped at 800 bytes and the tools/list result, with one configured tier, at 3072 bytes, both measured on what the MCP server actually serves (decision: D1, round 1) (evidence: runner/mcp.go; runner/mcp_tools.go) (assumption: the caps 800 and 3072 bytes are acceptable; current sizes are about 580 and 2400 bytes) (source: request)
- Guarantee: hook allow 0-byte output; a pre-tool-use call that is allowed writes nothing to stdout, and a lone newline fails the test (decision: D2, round 1) (evidence: cmd/rel/main.go; cmd/rel/lean_sessions_test.go; runner/hooks.go) (source: request)
- Default list byte caps cover `rel sessions list`, `rel sessions find` and `relajo_sessions` at 16 KiB each and `rel job list` at 24 KiB, with at least 100 seeded records holding long text; fleet output keeps its existing cap test and lists without a default limit are left unchanged (decision: D3, round 1) (evidence: cmd/rel/main.go; cmd/rel/sessions_cmd.go; runner/mcp_tools.go; runner/fleet_bound_test.go) (assumption: these are the default lists meant and the caps are acceptable) (source: request)
- Indexed query plans are enforced for pending message delivery, the job of a session and queued local job dispatch, by explaining the same statement production runs so that a query that stops using its index fails; session listing plans stay covered by the existing test (decision: D4, round 1) (evidence: runner/store.go; runner/meter.go; runner/sessions_list_perf_test.go) (assumption: these are the hot paths meant) (source: request)
- Add index `idx_jobs_session_id` on `jobs(session_id, created_at)` and raise `schemaVersion` to 3 so existing databases get it, because the job-of-a-session lookup used by hooks scans the jobs table today (decision: D5, round 1) (evidence: runner/store.go) (assumption: EXPLAIN QUERY PLAN on a fresh store showed SCAN jobs for that lookup; adding the index is wanted) (source: request)
- Every budget assertion failure message contains `budget:` and says got and want (decision: D6, round 1) (evidence: runner/sessions_list_perf_test.go) (assumption: a common `budget:` marker in failure messages is acceptable) (source: request)
- A budget failure message names its surface right after the marker, as `budget: pre-tool-use`, `budget: sessions list`, `budget: job list`, `budget: instructions`, `budget: tools/list`, `budget: relajo_sessions`, `budget: TakeUndeliveredMessages`, `budget: FindJobForSession` or `budget: ListQueuedLocalJobs`; the `rel sessions find` cap is already enforced by the existing test and gets no second one (decision: D7, round 1) (evidence: cmd/rel/main.go; runner/store.go; runner/meter.go; runner/mcp_tools.go) (assumption: these surface labels are acceptable; the existing find test failed with its 16384 byte limit when find output was enlarged in the first readiness run) (source: request)
- The budget tests are added as new test functions in `cmd/rel` or `runner`; the acceptance runs only the added ones against each regression (decision: D8, round 1) (evidence: runner/sessions_list_perf_test.go; cmd/rel/bound_output_test.go) (assumption: new test functions, not assertions appended to existing ones, are acceptable) (source: request)

## Source comparison
- MCP schema/instructions byte caps: D1.
- Hook allow 0-byte output: D2.
- Default list byte caps: D3 and D7.
- Indexed SQLite query plans on hot paths: D4 and D5.
- Deterministic regression tests in `go test ./...`: D1, D6 and D8; tests use temporary directories, an isolated HOME and no network.

## Tests
- MCP instructions and tool schemas stay within their byte caps: new budget test in runner (integration)
- An allowed pre-tool-use hook writes 0 bytes: new budget test in cmd/rel (integration)
- The default session list, job list and MCP session list stay within their byte caps: new budget tests in cmd/rel and runner (integration)
- The default session search stays within its byte cap: cmd/rel/sessions_find_bound_test.go (existing)
- Hot path statements are answered by their indexes: new budget test in runner (integration)
- An existing database gets the new index on open: runner/store_schema_test.go (existing)

## Feasibility
- none
