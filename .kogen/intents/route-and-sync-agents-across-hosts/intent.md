# Route and sync agents across hosts cleanly

Slug: route-and-sync-agents-across-hosts
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### Route and sync agents across hosts cleanly

Depends-on: consolidate-cli-commands

### Problem

Cross-host session coordination has four compounding gaps:

1. Full-catalog session export across hosts transfers ~18 MB per machine (~96.5 GB/day across 4 peers if polled every minute).
2. Fresh SSH handshakes add ~250 ms overhead on every remote call.
3. A newly started session on another host is invisible until manual sync runs.
4. A parent dispatching a remote worker cannot steer or message that worker by session UUID because remote job status omits the worker's session ID and non-deterministic harnesses do not link their session back to the dispatching job.

### Need

- Reuse multiplexed SSH connections (`ControlMaster` with bounded persist and clean teardown) for cross-host commands instead of opening a fresh SSH handshake on every call.
- Support incremental delta session export (`--since <timestamp>`) so cross-host catalog sync transfers only newly created or updated rows rather than the full catalog, while keeping background network and CPU load at zero when idle (no periodic full-catalog polling).
- On a local session UUID miss during peer messaging, status checks, or session inspection, probe configured peer hosts on demand, cache the discovered `uuid -> host` mapping locally, and route transparently (failing cleanly if unreachable or unknown on all hosts).
- Link every spawned worker session to its dispatching `job_id` across all harnesses (including harnesses without a launch-time session-ID flag, via environment propagation), return the worker's `session_id` in remote job status output, and let callers inspect or message a remote worker transparently using either its `job_id` or its `session_id`.

### Acceptance

All checks run on the Build host using temporary configs/databases and synthetic SSH/harness stubs:

- Running multiple cross-host calls against a synthetic SSH stub verifies multiplexed SSH flags are passed (and no stale socket leaks after cleanup).
- Exporting sessions with `--since <timestamp>` outputs only sessions updated at or after that timestamp (0 rows when nothing changed, matching subset when rows change), while full export without `--since` remains intact.
- Messaging or checking an unknown local UUID queries configured peer host stubs on demand, caches the returned `uuid -> host` locally so a second lookup routes directly without re-probing all hosts, and returns a clear not-found/unreachable error when absent everywhere.
- Spawning a worker through a stub harness that generates its own session ID links that session to the dispatching `job_id`, remote job status output includes the linked `session_id`, and messaging or checking by either `job_id` or `session_id` resolves and routes to the worker's host.
