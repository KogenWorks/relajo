# Speed up usage statistics on large history

Slug: fast-stats-split-unlinked-sessions
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### Speed up usage statistics on large history
### Problem
The usage statistics report joins every session against jobs even when most sessions have no job, taking over 25 ms on a large history.
### Need
Aggregate sessions without a job directly from an indexed scan and join only job-linked sessions so rel stats stays under 25 ms with identical totals.
### Acceptance
1. rel stats produces identical totals across all filters (no filter, tiers, harness, since).
2. Unlinked sessions are aggregated without joining the jobs table.
