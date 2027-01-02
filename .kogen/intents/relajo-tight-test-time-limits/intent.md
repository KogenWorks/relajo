# Fix tight test time limits in relajo

Slug: relajo-tight-test-time-limits
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### Fix tight test time limits in relajo

Slug: relajo-tight-test-time-limits

### Problem
Several tests in `relajo` enforce short wall-clock limits around real subprocesses, SQLite writes, or goroutine wakeups. Under heavy host load, valid code fails these tests and blocks finished builds.

1. `runner/brief_and_run_test.go:127,146,157,183` (`TestRunJobEnvTimeoutAndOutputFiles`) — Sets `HangTimeout: 50 * time.Millisecond` across four real `/bin/sh` jobs. Under high load, starting `/bin/sh` for `envJob` takes longer than 50ms before printing output, so the hang guard terminates it (`terminated by the hang guard after 50ms without output`). This test has failed in two recorded build runs on a loaded host and passed 3 of 3 times in isolation.
2. `runner/wait_test.go:41,59` (`TestJobWaitWakesPromptlyOnFinish`) — Sleeps `80ms`, finishes a job, and asserts `elapsed <= 200ms` against a `5s` wait timeout. High scheduling or SQLite latency breaks the 200ms cap.
3. `runner/wait_test.go:97,115` (`TestJobWaitWakesPromptlyAcrossStores`) — Same pattern across two SQLite stores with an `elapsed <= 250ms` cap against a `5s` wait timeout.
4. `runner/mcp_wait_timeout_test.go:26-32,68` (`TestMCPServerWaitExceedsDefaultToolTimeout`) — Uses `toolTimeout: 100ms`, `finishAfter: 220ms`, and `waitTimeout: "450ms"` (~2x margin). Scheduling delay past 450ms causes the test to time out instead of returning `status=finished`.
5. `cmd/rel/main_test.go:278,293`, `runner/runner_test.go:189`, and `cmd/rel/remote_cli_test.go:171,218,233` — Poll for subprocess PID files and database rows with `3s`–`5s` deadlines, plus a fixed `time.Sleep(100ms)` before stopping a child process in `remote_cli_test.go:233`.

### Need
- Loaded hosts must not fail these tests due to shell startup, SQLite write latency, or goroutine scheduling delays.
- Where a limit is only a guard (startup, PID file polling, `envJob`, `loudFailJob`), raise it to a generous hang guard or wait on an explicit readiness event.
- Where a limit proves a behaviour, keep it provable and below the unstopped duration:
  - In `runner/brief_and_run_test.go`, isolate the hang-guard check from unrelated jobs (or raise `HangTimeout` clearly above shell startup and adjust `longTimeoutJob` accordingly). Keep `shortTimeoutJob`'s `Timeout` clearly below `sleep 5` (e.g. up to `1s`) so timeout termination stays proven.
  - In `runner/wait_test.go`, raise the `200ms`/`250ms` wakeup caps to up to `2s` (still well below the `5s` wait timeout, and below any interval at which waiting would fall back to looking again by itself) or signal wakeup via an event.
  - In `runner/mcp_wait_timeout_test.go`, widen the margin between `finishAfter` and `waitTimeout` (or finish the job from a channel/event after the tool timeout window) while keeping `waitTimeout` above `toolTimeout`.
  - In `cmd/rel/remote_cli_test.go:233`, synchronize on readiness instead of a fixed `100ms` sleep.
- A real hang must still end by itself and name its cause. No behaviour check is removed.

### Acceptance
- Every listed test passes under repeated runs without relying on tight wall-clock margins.
- `TestRunJobEnvTimeoutAndOutputFiles` still proves env passing, completing after the hang window, stopping `sleep 5` on job timeout, and capturing output files.
- `runner/wait_test.go` still proves `JobWait` wakes promptly before the `5s` timeout both in-store and cross-store.
- `TestMCPServerWaitExceedsDefaultToolTimeout` still proves `relajo_wait` outlives `toolTimeout` and returns `status=finished` or timeout summary as configured.
- `cmd/rel/remote_cli_test.go`, `cmd/rel/main_test.go`, and `runner/runner_test.go` still prove child PID recording and clean stop.
- Normal `go test -race ./...` and project checks stay green.
