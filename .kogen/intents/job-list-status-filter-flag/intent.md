# Add a status filter to rel job list

Slug: job-list-status-filter-flag
Model: not applicable — a read-only filter over stored job statuses with no new state
Acceptance:
- .kogen/intents/job-list-status-filter-flag/acceptance.feature
- features/steps/job-list-status-filter-flag__steps.js

`rel job list --status <status>` lists only the jobs with that status, so callers can filter jobs without grepping. It works with the text, `--jsonl` and `--json` output and together with `--limit`, `--full` and `--namespace`. Without `--status` the command behaves as it does now. Nothing is removed. The MCP tools are not changed. Describe the flag in the command's help and in the README paragraph that covers `rel job list`.

## Decisions
- The accepted values are the job statuses `queued`, `running`, `finished`, `failed` and `unreachable`; one value per call (evidence: runner/store.go) (source: request)
- Any other value fails with a non-zero exit and an error naming the given value and the accepted ones, instead of printing an empty list; there are no synonyms such as `done` (assumption: rejecting unknown values is wanted) (source: request)
- The filter applies before the limit and the default output bound, so `--limit N` returns the N newest matching jobs and `showing N of M` counts matching jobs only, still newest first (assumption: the limit should count matching jobs) (source: request)
- The filter uses the status after the remote refresh that `job list` already does: with `--status`, refresh remote jobs that have not ended before filtering, still polling each host at most once per call. A job stored as running that its host reports finished is listed under `finished`, not `running` (evidence: runner/remote.go; cmd/rel/main.go) (source: request)
- No matching job is a successful empty listing, `[]` with `--json` (assumption: an empty result is not an error) (source: request)

## Source comparison
- addressed: `--status` flag on `rel job list`; see the first paragraph and Decisions.
- addressed: the examples `running`, `queued`, `finished`, `failed`; all accepted, plus the existing `unreachable` status.
- addressed: filtering without grepping; the status outline and the limit scenario.

## Tests
- Only jobs with the requested status are listed, in text and JSON: a CLI test in cmd/rel/job_list_status_test.go (scenario)
- The limit counts matching jobs: a case in cmd/rel/job_list_status_test.go (scenario)
- An unknown status is rejected: a case in cmd/rel/job_list_status_test.go (scenario)
- Remote jobs are filtered by their refreshed status with one poll per host: a case in cmd/rel/job_list_status_test.go (integration)
- Listing without `--status` is unchanged: cmd/rel/job_list_order_test.go and cmd/rel/remote_wait_sync_cli_test.go (existing)

## Feasibility
- none
