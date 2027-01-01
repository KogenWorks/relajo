# Eliminate 50 ms wait polling delay

Slug: adaptive-backoff-on-job-wait
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### Eliminate 50 ms wait polling delay
### Problem
Waiting for a finished local job checks for completion on a fixed 50 ms interval, adding up to 50 ms of unnecessary delay on fast jobs.
### Need
Check for job completion immediately (starting at 1 ms) and back off smoothly up to 50 ms when idle.
### Acceptance
1. Waiting for a fast local job detects completion within a few milliseconds instead of waiting for a fixed 50 ms tick.
2. Idle waits still back off to avoid busy-looping.
