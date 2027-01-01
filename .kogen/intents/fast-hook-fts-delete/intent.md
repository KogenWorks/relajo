# Make hook runs under 10 ms on large DBs

Slug: fast-hook-fts-delete
Model: not applicable — the change only alters how and when one session's search row is replaced
Acceptance:
- .kogen/intents/fast-hook-fts-delete/acceptance.feature
- features/steps/fast-hook-fts-delete__steps.js
- features/steps/fast-hook-fts-delete__driver/main.go

Running a hook on a large session database stays under 10 ms: the search-index delete is narrowed by session id and redundant index rebuilds are skipped. The change is in how `runner/catalog.go` keeps the `sessions_fts` rows.

## Decisions
- A session keeps exactly one row in the search index, however often it is written. This also holds for a session whose id has no letters or digits, such as `!!`. Writes for every other session stay on the fast path. (decision: D1, round 1) (evidence: runner/catalog.go) (source: request)
- For an id with no letter or digit, such as `!!`, the old search row is removed the way it is today, by the id column alone. Every other id, including one written for the first time, uses only a delete narrowed by a search-index match on the session id and then checked for the exact id; finding no row does not lead to the unnarrowed delete. (decision: D2, round 1) (evidence: runner/catalog.go; runner/store.go) (source: request)
- A write skips the rebuild only when the session already has exactly one search row and that row equals the values the index would get now; otherwise the row is replaced. (decision: D3, round 1) (evidence: runner/catalog.go) (source: request)
- A session keeps exactly one row in the search index, however often it is written. Writes of one session that overlap leave one row too: the removal of the old row and the insert of the new one are applied in one transaction. (decision: D6, round 1) (evidence: runner/catalog.go; runner/store.go) (revises: D5 because its open limit allowed two rows after overlapping writes, and one transaction keeps the guarantee) (source: request)
- Hook runs on a large session database stay under 10 ms, as the request asks; the figure is for the whole `rel hook run` call. Open limit beside it: the acceptance times only the hook's work through the `runner` functions, as the fastest of 100 tries on 20,000 indexed sessions, which is a necessary part of that figure and not all of it. (decision: D7, round 1) (evidence: cmd/rel/main.go) (assumption: confirm that timing the hook's work is enough proof; on the shaping host a whole run with the control implementation took about 7.5 ms with the database in memory and 9 to 11 ms with it on disk) (revises: D4 because the whole run is what the request bounds, and the narrower timing is only a limit of the proof) (source: request)

## Source comparison
- Narrow the search-index delete by session id: addressed, D2.
- Skip redundant index rebuilds: addressed, D3.
- Hook latency under 10 ms on large databases: addressed, D7, with the stated limit of the proof.
- Exactly one search row per session, and `!!` removed as today: addressed, D1, D2 and D6; the second scenario covers overlapping writes.
- Writes for every other session stay on the fast path: addressed, D2; the new-session latency step in the acceptance covers a first write.

## Proof size
No existing step can time a hook's work on a large database apart from the host's process start, or start many writes of one session at the same moment. The driver under `features/steps/fast-hook-fts-delete__driver/` calls the same exported `runner` functions that `rel hook run` uses. The other row checks run through the real `rel hook run` command.

## Tests
- A session has exactly one search row with its latest values after repeated writes, also for the id `!!`: add a test in `runner/catalog_test.go` (integration)
- Overlapping writes of one session leave exactly one search row: add a test in `runner/catalog_test.go` (integration)
- A write that changes nothing searchable keeps the row, and a write that changes a searchable value replaces it: add a test in `runner/catalog_test.go` (integration)
- Hook work stays under 10 ms on a large database: the acceptance scenario (scenario)
- Search still finds sessions by their indexed values: `runner/catalog_test.go` and `cmd/rel/sessions_find_bound_test.go` (existing)

## Feasibility
- none
