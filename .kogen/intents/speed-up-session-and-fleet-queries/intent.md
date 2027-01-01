# Speed up session and fleet queries

Slug: speed-up-session-and-fleet-queries
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### Speed up session and fleet queries

### Problem
`rel sessions list` and `rel fleet` perform N+1 filesystem and transcript scans per session and query high-cardinality SQLite tables (`sessions` with 13k+ rows, `jobs`, `messages`) that lack secondary indexes, while the store restricts itself to a single open connection. On a machine with large local history, `rel sessions list` hangs for over 11s and `rel fleet` takes 1.65s–2.00s.

### Need
Eliminate N+1 filesystem and transcript scans in `rel sessions list` and `rel fleet`, add missing secondary indexes on frequently queried SQLite tables (`sessions`, `jobs`, `messages`), and allow concurrent read access in WAL mode so read queries do not serialize behind writes.

### Acceptance
1. `rel sessions list` and `rel fleet` return results from indexed store state without scanning per-session transcript directories on every listing call.
2. Querying `sessions` by state/host, `job_id`, or `parent_session_id`, `jobs` by status/host/lease, and `messages` by session/delivery state uses secondary indexes.
3. Concurrent read queries (such as `rel sessions list` or `rel fleet --local`) do not block behind unrelated write transactions in WAL mode.
4. Session metadata, state, and fleet counts remain accurate and match existing output schemas.
