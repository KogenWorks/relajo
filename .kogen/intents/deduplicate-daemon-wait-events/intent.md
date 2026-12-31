# Deduplicate daemon wait events for queued jobs

Slug: deduplicate-daemon-wait-events
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### Deduplicate daemon wait events for queued jobs

Slug: deduplicate-daemon-wait-events

### Problem

Queued jobs blocked on quota/meter floors or host headroom limits record a duplicate wait event on every daemon tick — producing tens of thousands of identical wait events within an hour (38,350 events recorded in live dogfooding).

### Need

- Record a wait event and wait-reason update only when a queued job's wait reason changes (or at most once per minute while unchanged), never every tick.
- Preserve prompt dispatch once the queued job is unblocked.

### Acceptance

- Synthetic Build-host check queuing a job blocked by a quota/meter floor or host headroom limit across 30+ consecutive ticks verifies at most one wait event is recorded for an unchanged wait reason.
- A new wait event is recorded when the wait reason changes, and the job dispatches promptly once unblocked.
