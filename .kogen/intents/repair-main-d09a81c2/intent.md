# Fix flaky TestMCPServerToolCallTimeout deadline

Slug: repair-main-d09a81c2
Model: not applicable — this change only adjusts a test timeout in runner/mcp_concurrency_test.go and introduces no new state or transitions
Acceptance:
- .kogen/intents/repair-main-d09a81c2/acceptance.feature
- features/steps/repair-main-d09a81c2__steps.js
- features/steps/repair-main-d09a81c2__check/main.go

Repair red `main` on `KogenWorks/relajo` caused by commit `d09a81c26c2c7ab75f7dc950db5d4de4ec6599e2`, where `CGO_ENABLED=1 go test -race ./...` failed in `runner` with:

- `ENABLED=1 go test -race ./...`
- `ok  	github.com/KogenWorks/relajo/cmd/rel	23.419s`
- `--- FAIL: TestMCPServerToolCallTimeout (2.42s)`
- `mcp_concurrency_test.go:256: post-timeout response = {JSONRPC:2.0 ID:2 Result:{Content:[{Type:text Text:tool "relajo_sessions" timed out after 120ms}] IsError:true} Error:<nil>}, want id=2 isError=false`
- `FAIL`
- `FAIL	github.com/KogenWorks/relajo/runner	54.142s`
- `exit 1`

In `runner/mcp_concurrency_test.go`, `TestMCPServerToolCallTimeout` passes `120*time.Millisecond` to `newConcurrentTestMCP`, applying that tight 120ms wall-clock deadline to both the hung `relajo_status` call and the real post-timeout `relajo_sessions` call. Under parallel `go test -race` load, `relajo_sessions` (config stat, binary stat, and SQLite query) can exceed 120ms and return a timeout error instead of succeeding.

Update `TestMCPServerToolCallTimeout` to pass a `ToolTimeout` strictly greater than `120ms` and strictly less than `readResponse`'s `5 * time.Second` wait deadline so the hung `relajo_status` call still times out before `readResponse` expires (returning `isError=true` with a message containing `timed out`), while the post-timeout `relajo_sessions` call is no longer starved by the 120ms deadline under `-race`. Do not change production code in `runner/mcp.go`, `runner/mcp_tools.go`, or `runner/store.go`, and do not change `TestMCPServerWaitValidationAndOtherToolsStillTimeout` in `runner/mcp_wait_timeout_test.go`.

## Decisions
- Raise `ToolTimeout` in `TestMCPServerToolCallTimeout` above `120*time.Millisecond` while keeping it strictly below `readResponse`'s `5 * time.Second` deadline so the hung `relajo_status` call times out before `readResponse` fails and the post-timeout `relajo_sessions` call has headroom under `-race` (evidence: runner/mcp_concurrency_test.go) (source: request)
- Keep `runner/mcp.go`, `runner/mcp_tools.go`, `runner/store.go`, and `runner/alias_peers.go` unchanged because `pollRemoteJob` does not hold a SQLite connection across `RunSSH`, `MCPServer` holds `stateMu` only during stat/config reload, and `d09a81c26c2c7ab75f7dc950db5d4de4ec6599e2` only altered tool description text (evidence: runner/mcp.go; runner/mcp_tools.go; runner/store.go; runner/alias_peers.go) (source: request)
- Keep `TestMCPServerWaitValidationAndOtherToolsStillTimeout` unchanged because its `120ms` case asserts a timeout error on a hung `relajo_status` call rather than success of a real local query (evidence: runner/mcp_wait_timeout_test.go) (source: request)
- Ensure all declared checks in `.kogen/project.yaml` pass, including `CGO_ENABLED=1 go test -race ./...` (evidence: .kogen/project.yaml) (source: request)

## Source comparison
- `KogenWorks/relajo` `main` commit `d09a81c26c2c7ab75f7dc950db5d4de4ec6599e2`: addressed by repairing the tight `120*time.Millisecond` timeout in `TestMCPServerToolCallTimeout` in `runner/mcp_concurrency_test.go`.
- `CGO_ENABLED=1 go test -race ./...` (failure excerpt `ENABLED=1 go test -race ./...`, `ok  	github.com/KogenWorks/relajo/cmd/rel	23.419s`, `--- FAIL: TestMCPServerToolCallTimeout (2.42s)`, `mcp_concurrency_test.go:256: post-timeout response = {JSONRPC:2.0 ID:2 Result:{Content:[{Type:text Text:tool "relajo_sessions" timed out after 120ms}] IsError:true} Error:<nil>}, want id=2 isError=false`, `FAIL`, `FAIL	github.com/KogenWorks/relajo/runner	54.142s`, `exit 1`): addressed by keeping `relajo_status` timeout assertion intact below `readResponse`'s `5 * time.Second` deadline while giving the post-timeout `relajo_sessions` call sufficient headroom under `-race`.
- Production MCP timeout behavior (`runner/mcp.go` `DefaultToolTimeout`, `handleToolCall`, `relajo_wait` exemption): preserved unchanged.

## Tests
- `TestMCPServerToolCallTimeout` uses a `ToolTimeout` strictly between 120ms and 5s and succeeds on the post-timeout `relajo_sessions` call under `-race`: update `TestMCPServerToolCallTimeout` in `runner/mcp_concurrency_test.go` (regression)
- Full repository race suite passes: `CGO_ENABLED=1 go test -race ./...` (existing)

## Proof size
A single scenario with a small Go AST helper (`features/steps/repair-main-d09a81c2__check/main.go`) is used because `TestMCPServerToolCallTimeout` passes when run in isolation on the unchanged tree and only flakes under parallel `-race` load. Parsing `runner/mcp_concurrency_test.go` with `go/parser` and `go/ast` verifies deterministically that `TestMCPServerToolCallTimeout`'s `ToolTimeout` is strictly greater than `120ms` and strictly less than `readResponse`'s `5 * time.Second` deadline without regex parsing, and running `TestMCPServerToolCallTimeout` with `CGO_ENABLED=1 go test -race -count=1 -v` confirms the test executes and passes.

## Feasibility
- none
