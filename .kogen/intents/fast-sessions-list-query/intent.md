# Speed up sessions list query

Slug: fast-sessions-list-query
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### Speed up sessions list query

### Problem
`rel sessions list` and `relajo_sessions` take ~2.0-2.1s on a 13k-session catalog, exceeding the 100ms local CLI budget.

### Need
Read bounded indexed rows from the local database without rescanning or processing the full catalog on every list call.

### Acceptance
1. Listing sessions queries only the bounded result set from indexed columns.
2. Output remains identical for active/recent sessions.
