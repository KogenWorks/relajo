# Format session start times as RFC3339

Slug: format-session-started-at-timestamps
Model: not applicable — output formatting only, with no state change
Acceptance:
- .kogen/intents/format-session-started-at-timestamps/acceptance.feature
- features/steps/format-session-started-at-timestamps__steps.js

`started_at` in `rel sessions list` and the related session show output becomes a human-readable RFC3339 timestamp instead of a raw unix epoch integer. Only the printed form changes.

`describeOwningHost` in `runner/mcp_tools.go` decodes the `rel sessions show` JSON of another host into `runner.CatalogRow`, whose `started_at` is an integer. It must keep working with the new string form.

## Decisions
- `rel sessions list` (text and `--json`) and `rel sessions show` print `started_at` as an RFC3339 string in UTC with whole seconds, replacing the unix epoch integer (decision: D1, round 1) (evidence: cmd/rel/sessions_cmd.go) (assumption: UTC rather than local time, as the neighbouring time fields of the same commands already print) (source: request)
- A session with no recorded start has no `started_at` in any list or show output, also with `--full` or `--limit` (decision: D2, round 1) (evidence: cmd/rel/sessions_cmd.go) (assumption: omitting the field is preferred over printing the 1970 epoch or the integer 0) (source: request)
- The stored value, the `rel sessions export`, `import` and `sync` rows and the `rel sessions add` confirmation line keep the integer `started_at` (decision: D3, round 1) (constraint: Do not change the type of the StartedAt field of runner.CatalogRow) (evidence: runner/catalog.go; cmd/rel/main.go) (assumption: the `sessions add` confirmation is not list or show output) (source: request)
- `relajo_status` for a session on another host accepts that host's `rel sessions show` output with `started_at` as either a string or an integer (decision: D4, round 1) (evidence: runner/mcp_tools.go) (assumption: an older rel that has not been upgraded cannot parse the string from an upgraded host; no compatibility layer is added for it) (source: request)

## Source comparison
- `started_at` in `rel sessions list` as RFC3339 instead of epoch integers: addressed by D1 and D2 and the first scenario.
- Related session list/show output: `rel sessions show` is addressed by D1; data exchange and `sessions add` are left unchanged by D3; `find`, `fleet` and `relajo_sessions` print no `started_at`.
- Other hosts reading show output: addressed by D4 and the second scenario.

## Tests
- List text, list JSON and show print the RFC3339 UTC start time and omit an unknown one: add a test to cmd/rel/sessions_cli_test.go (integration)
- `relajo_status` reads show output of another host with a string or integer start time: add a test to runner/mcp_status_poll_test.go (integration)
- Export keeps the integer start time: the format-session-started-at-timestamps acceptance scenario (scenario)

## Feasibility
- none
