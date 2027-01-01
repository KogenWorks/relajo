# Surface unreachable remote running jobs

Slug: reconcile-remote-running-jobs-on-host-failure
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### Surface unreachable remote running jobs
### Problem
When a remote host reboots or becomes unreachable over SSH, queued remote jobs are held, but already-running remote jobs stay marked running indefinitely on the coordinator host until the remote daemon returns.
### Need
Surface unreachable remote running jobs promptly and reconcile them automatically as soon as the remote host recovers, so callers never hang on stale running status.
### Acceptance
1. When a remote host is unreachable, already-running remote jobs are surfaced as unreachable rather than staying silently marked running.
2. Once the remote host recovers, remote job status reconciles automatically.
