# Wake background runner immediately on job enqueue

Slug: instant-wake-on-local-job-enqueue
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### Wake background runner immediately on job enqueue
### Problem
The background runner checks for newly queued local jobs on a fixed 100 ms polling interval instead of waking immediately when a job is added.
### Need
Notify the running local background runner immediately when a job is queued so local dispatch starts without waiting for the next polling tick.
### Acceptance
1. Adding a local job wakes the running background runner immediately without waiting up to 100 ms for the next poll tick.
2. Existing polling fallback still works if the wake socket is unavailable.
