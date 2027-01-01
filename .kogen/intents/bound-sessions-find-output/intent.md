# Bound sessions find output

Slug: bound-sessions-find-output
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### Bound sessions find output

### Problem
`rel sessions find` emits 81 KB (~20k tokens) by default, filling orchestrator context windows.

### Need
Bound default result count and per-row snippet size on `rel sessions find`, with `--limit` and `--full`.

### Acceptance
1. `rel sessions find <query>` defaults to bounded output.
2. Passing `--full` returns all matching sessions.
