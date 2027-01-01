# Aggregate rel stats in SQL

Slug: fast-stats-sql-aggregation
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### Aggregate rel stats in SQL

### Problem
`rel stats` (41.2 ms) exceeds the 25 ms ceiling because it loads all job and session rows into memory and scans jobs without a creation-time index.

### Need
Aggregate counts and token/cost totals directly in the database query and index jobs by creation time.

### Acceptance
1. `rel stats` returns identical totals and breakdowns (including time-window and harness filters) using database-side aggregation.
