# Make worker dispatch and tool server work

Slug: make-worker-dispatch-work
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### Make worker dispatch and tool server work

### Problem

Agents delegating work through Relajo cannot run workers end to end today: spawning fails when a tier omits a capability, rejects working-directory or routing arguments with a misleading bypass-permission error, only queues an idle database row because no persistent background executor is installed or started (and starting one from inside an agent session would die whenever that agent is killed), and exposes only one terse spawn tool with no way to check status/output, list sessions, or message another session. Direct session-start also lacks working directory, capability/host routing, and background execution.

### Need

- Make `rel init` install and start a persistent user-level background service for `rel serve` (with `KeepAlive` on macOS and a user service unit on Linux; previewed in `--dry-run`, skippable via `--no-service`, idempotent on reruns) so the executor survives closing terminals, killing any agent, and reboots.
- When spawning a local worker while no background service is running for that database (e.g., in tests or before service installation), still execute the worker in a detached process independent of the calling agent's process group so queued jobs never sit idle forever and killing the caller does not kill the worker.
- Allow configured tiers without an explicit capability to run locally by default, while still dispatching to a matching configured remote host when a tier or call requests a remote capability.
- Support working directory (`cwd`), optional capability/host override, and optional tier on both the spawn tool and direct session start, returning clear validation errors (never mentioning bypass permissions for unrelated arguments).
- Expand the tool server to 4 self-documenting tools whose descriptions state available tiers, async/sync behavior, and return format: `relajo_spawn` (spawn/run worker with `task`, optional `tier`, `cwd`, `capability`), `relajo_status` (live job/session status, last action, and output/result), `relajo_message` (send/queue a message to a session by UUID), and `relajo_sessions` (search/list recent sessions).

### Acceptance

- `rel init --dry-run` reports the platform background service definition it would install; running `rel init` in an isolated temp `HOME` (with service-manager activation stubbed) writes a valid, idempotent `KeepAlive` service definition pointing at the `rel` binary, while `--no-service` skips writing it.
- A tier configured without a `capability` field succeeds when spawned via `relajo_spawn` and executes to completion in a detached process without a pre-started daemon, recording job completion and output.
- Passing `cwd` to `relajo_spawn` runs the worker in that directory; passing an unknown argument returns a plain unknown-argument error with no misleading bypass-permission text.
- Tool server `tools/list` exposes all 4 tools (`relajo_spawn`, `relajo_status`, `relajo_message`, `relajo_sessions`) with clear descriptions and valid input schemas; calling each tool against a temp database succeeds end to end.
- A tier or call requesting a capability registered only on a configured remote host still dispatches remotely (verified with a synthetic remote transport stub), and existing bypass-permission refusals remain enforced.
