# Drop leftover sessions stats covering index

Slug: drop-leftover-sessions-stats-covering-index
Model: not applicable — a one-time schema migration statement adds no meaningful state
Acceptance:
- .kogen/intents/drop-leftover-sessions-stats-covering-index/acceptance.feature
- features/steps/drop-leftover-sessions-stats-covering-index__steps.js

When `rel` migrates a database that still holds the index `idx_sessions_stats_covering` from an older schema, the index is dropped cleanly. The active stats index, `idx_sessions_stats`, stays and is the only stats index left. A database that never had the leftover index migrates without error. Other indexes, tables and stored rows are unchanged.

## Decisions
- After `rel` opens a database from an older schema, any leftover `idx_sessions_stats_covering` index is gone and only the active stats index `idx_sessions_stats` remains (evidence: runner/store.go; runner/events.go) (source: request)
- Raise `schemaVersion` in `runner/store.go` from 6 to 7, because `migrateStore` skips all schema statements when the recorded version is already current, so a version 6 database would otherwise keep the leftover index (evidence: runner/store.go) (source: request)
- Drop it with `DROP INDEX IF EXISTS idx_sessions_stats_covering` inside the existing migration transaction, next to the other index statements (evidence: runner/store.go) (source: request)
- No tracked code creates `idx_sessions_stats_covering`, so the leftover comes only from databases that record a schema version of 6 or lower (assumption: no database that records version 7 or higher holds this index) (source: request)

## Source comparison
- "any leftover `idx_sessions_stats_covering` index from older schemas is dropped cleanly during migration": addressed by the version raise, the `IF EXISTS` drop and the acceptance scenario.
- "leaving only the active stats index": addressed by keeping `idx_sessions_stats`, which `runner/events.go` requires through `INDEXED BY`; the scenario lists the stats indexes exactly.
- Literal `idx_sessions_stats_covering`: preserved unchanged.

## Tests
- A version 6 database holding `idx_sessions_stats_covering` loses it on open and keeps `idx_sessions_stats`: add a test to `runner/store_schema_test.go` (integration)
- A current database skips schema statements and an outdated one migrates again: `TestOpenStoreMigratesOnlyOutdatedSchema` in `runner/store_schema_test.go` (existing)

## Feasibility
- none
