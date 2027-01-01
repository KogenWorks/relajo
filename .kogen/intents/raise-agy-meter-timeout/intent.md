# Raise agy usage meter timeout above 10s spikes

Slug: raise-agy-meter-timeout
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### Raise agy usage meter timeout above 10s spikes

### Problem
Probing `agy usage --json` routinely takes 5.0 to 7.5 seconds and occasionally spikes past 10 seconds. Because the meter probe enforces a 10-second timeout, transient spikes kill the subprocess with `signal: killed` and leave `agy` quota readings missing or stale.

### Need
Increase the timeout for `agy usage` meter probes above 10 seconds (for example, 15–20 seconds) so normal latency spikes complete cleanly without false kills.

### Acceptance
- A meter probe where `agy usage --json` takes 12 seconds completes and records the updated usage reading instead of failing with `signal: killed`.
- A hung `agy usage --json` process that never exits is still terminated once the raised timeout expires.
