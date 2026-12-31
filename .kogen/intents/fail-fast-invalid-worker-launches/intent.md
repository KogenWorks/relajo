# Fail fast on invalid worker launches and stalls

Slug: fail-fast-invalid-worker-launches
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### Fail fast on invalid worker launches and stalls

Depends-on: wait-and-batch-worker-status

### Problem

Live multi-worker orchestration still hits silent stalls, avoidable launch failures, noisy output, and blind troubleshooting:

1. Spawning a job with an unregistered capability (or a capability whose registered host mismatches the local hostname) silently accepts the job and leaves it stuck in `queued` indefinitely with no clear wait reason.
2. Launching a worker whose configured model identifier already encodes an effort suffix passes a redundant `--effort` flag, causing harnesses that disallow combining both to fail immediately.
3. Every worker launched on harnesses without a subagent-disabling flag prepends a multi-line diagnostic warning banner to its stored job output.
4. The background service writes nothing to its log file during startup, dispatch, skips, or errors, and MCP clients have no tool to stop a hung or obsolete worker without shelling out.

### Need

- Validate requested capabilities on spawn (`relajo_spawn` and `rel job add`): fail fast with an actionable error listing available capabilities when no local or configured remote host offers the requested capability; treat locally registered capabilities with an empty host as matching the local host; record a clear `wait_reason` whenever a queued job is waiting on capacity or host availability so status queries show why it has not started.
- Omit the redundant `--effort` flag when a configured model identifier already carries an effort tier suffix (e.g., `-low`, `-medium`, `-high`, `-xhigh`).
- Keep non-error harness capability warnings out of stored worker job results so job output contains only the worker's actual response/error.
- Emit concise lifecycle lines (startup, job dispatch, skip/wait reason, job failure/stop) from `rel serve` so the service log is actionable.
- Expose `relajo_stop` in MCP (matching `rel job stop`) so coordinators can stop a running or queued worker by job ID without shell fallbacks.

### Acceptance

Synthetic Build-host checks using temporary configs/DBs and stub harnesses:

- Calling `relajo_spawn` or `rel job add` with an unknown capability fails immediately with an error naming registered capabilities instead of leaving a stuck `queued` row; a capability registered with empty host dispatches locally; a job waiting on a full capability slot reports a non-empty `wait_reason` in status output.
- Spawning a stub worker whose model ends with an effort suffix (`-low` / `-medium` / `-high`) omits `--effort` from the launched argv while non-suffixed models still receive `--effort`.
- Completed worker job results contain no diagnostic warning banner header.
- Running `rel serve` over a dispatch/skip/failure cycle writes non-empty lifecycle log lines to stderr/stdout.
- Calling MCP `relajo_stop` with a running or queued stub job ID terminates/cancels the job and marks its status stopped/failed cleanly.
