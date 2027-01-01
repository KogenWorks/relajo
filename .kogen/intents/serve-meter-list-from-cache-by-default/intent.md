# Serve meter list from cache by default

Slug: serve-meter-list-from-cache-by-default
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### Serve meter list from cache by default

### Problem
Running `rel meter list` unconditionally refreshes usage from every configured account and meter command synchronously before printing anything. On measured hosts this takes 4.96s to 9.40s even when the daemon already has recent readings in the local store.

### Need
Make `rel meter list` read cached usage readings from the local store by default, displaying each reading's age or staleness and any recorded `last_error` when a background refresh failed. Add an explicit `--refresh` flag to force a live synchronous refresh when fresh readings are needed on demand.

### Acceptance
1. `rel meter list` without flags reads cached readings from the local store without invoking live meter commands or external usage runners, returning immediately.
2. Output clearly indicates when a reading is stale or when the last background refresh failed (`last_error`), while still showing the last known values.
3. `rel meter list --refresh` performs a live refresh across configured accounts, updates the cached readings, and prints the updated results.
4. JSON output (`rel meter list --json`) includes the same cached/refreshed readings along with staleness and error state.
