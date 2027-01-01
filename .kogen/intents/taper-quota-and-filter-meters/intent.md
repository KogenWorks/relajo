# Taper quota reserve and filter stale meters

Slug: taper-quota-and-filter-meters
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### Taper quota reserve and filter stale meters

### Problem
A fixed 20% minimum-remaining quota floor strands up to 20% of a weekly allocation right before reset (for example, an account with 23.5% remaining and 3.3 hours left in a 168-hour week can only use 3.5% before being blocked). At the same time, unconfigured accounts, expired windows, unset reset timestamps, and stale readings remain in meter data and distort routing.

### Need
Taper the quota reserve down toward a small safety margin during the final hours before window reset, and exclude unconfigured accounts, expired windows, unset reset timestamps, and stale readings from routing decisions.

### Acceptance
- An account with 23.5% remaining and 3.3 hours left before weekly reset is eligible for dispatch until it reaches the tapered floor (~4.5%), rather than stopping at 20%.
- An account with 23.5% remaining and 74 hours left before weekly reset still enforces the full 20% reserve.
- Meter readings for disabled/unconfigured accounts, expired windows, unset reset timestamps, or readings older than the freshness threshold are excluded from account selection.
