# Keep rel serve alive on SQLite lock

Slug: prevent-serve-sqlite-busy-crash
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### Keep rel serve alive on SQLite lock

### Problem
When 4 concurrent background jobs finish at once, recording job results can fail with `database is locked (SQLITE_BUSY)`, causing `rel serve` to exit with code 1 and reap all 4 active workers as failed on restart.

### Need
`rel serve` must serialize or retry SQLite writes cleanly under concurrent job completions and never exit on a transient lock error.

### Acceptance
1. Launching 4 or more concurrent background jobs that finish simultaneously persists all job results and exit codes with zero `SQLITE_BUSY` errors.
2. `rel serve` remains running with zero restarts and zero reaped jobs.
