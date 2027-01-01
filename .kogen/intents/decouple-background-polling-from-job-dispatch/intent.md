# Decouple background polling from job dispatch

Slug: decouple-background-polling-from-job-dispatch
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### Decouple background polling from job dispatch

### Problem
The daemon's 100ms dispatch loop runs usage meter polling and remote-host polling synchronously on the main loop. Any slow or hanging meter command or unreachable remote host stalls job dispatch, wakeups, and status updates across the entire host. In addition, repeated `meter_wait` events are logged on every tick without deduplication, producing 38,350 duplicate `meter_wait` rows in the local event log during a single quota-wait window.

### Need
Run usage meter polling and remote-host polling asynchronously in the background, decoupled from the job dispatch loop. Enforce per-command timeouts on meter commands so a hanging command cannot wedge polling, and deduplicate consecutive `meter_wait` events so each wait window or state change is recorded once rather than on every 100ms tick.

### Acceptance
1. When a configured meter command or remote host hangs or takes several seconds to respond, queued local jobs still dispatch within the normal tick cadence without waiting for the slow poll to finish.
2. A hanging meter command is terminated after its per-command timeout and does not block subsequent polls or other accounts.
3. When all accounts for a tier remain below `min_remaining` across multiple consecutive ticks, `rel` records a single `meter_wait` event for that wait state instead of one row per tick; a new event is recorded only when the wait reason or reset time changes, or after a job successfully dispatches and later waits again.
4. Existing job dispatch, lease reaping, and wakeup behavior remain unchanged when meters and remote hosts respond normally.
