# Push limit and pointers to FTS find

Slug: fast-sessions-find-fts-limit
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### Push limit and pointers to FTS find

### Problem
`rel sessions find` (53.5 ms) exceeds the 25 ms search ceiling because searching parses JSON across every session row and only applies `--limit` after loading all matches.

### Need
Match pointers through the full-text index and apply the result limit directly in the database query when `--full` is not set.

### Acceptance
1. Searching a catalog of thousands of sessions returns bounded matches (including pointer matches) using indexed full-text lookup.
2. `--full` still returns all matches.
