# Notify parent only when a child job finishes

Slug: only-notify-parent-on-child-finish
Model: .kogen/intents/only-notify-parent-on-child-finish/model.qnt invariants=safety seed=1 samples=500 steps=30
Acceptance:
- .kogen/intents/only-notify-parent-on-child-finish/acceptance.feature
- features/steps/only-notify-parent-on-child-finish__steps.js

Long-running child workers send repeated `child_summary` messages (`outcome=accomplished`) to the parent session's inbox on every idle or summarizer pass while the child job is still `running` (observed on `@factory` `job-2121ef8ab1dd7457`: 5 messages, 11.4 KB). After this change a running child is neither marked accomplished nor reported, and the parent gets one `child_summary` when the child has finished.

The cause is in `SummarizeSession`: it treats a child as running only while its runtime state is busy, and it enqueues a digest after every pass that summarizes. The change is in `runner/`. The digest text, its bounds, the parent wake and the separate job completion wake stay as they are.

The passes a child makes while its job runs consume its transcript, so the report at job end must be made even when there is nothing new to summarize, and its outcome must be evaluated again instead of keeping `running`.

## Decisions
- A child session (one with a parent session) that belongs to a job has finished only when that job is finished or failed; while the job is queued, running or unreachable it has not, even if the session is idle or has exited. A child with no job record has finished when its session has exited or its process is gone; being idle between turns is not finishing. (decision: D1, round 1) (evidence: runner/catalog.go; runner/summarizer.go; cmd/rel/main.go) (source: request)
- Do not mark a running child job as accomplished or enqueue `child_summary` notifications until the child session or job has actually finished or exited; notify the parent once on terminal completion. Once is counted per child session, also across concurrent summarizer passes, so a reported child that is resumed later is not reported again. (decision: D2, round 1) (evidence: runner/store.go; runner/catalog.go) (assumption: a child session resumed after its report needs no second child_summary) (source: request)
- When the runner handles a finished or failed local job, it reports each not yet reported child session of that job, whether or not the transcript has grown and whether or not the parent session is in the database. The host that ran the job does this. (decision: D3, round 1) (evidence: runner/serve.go; runner/summarizer.go) (source: request)
- A child that has not finished records the existing outcome running, or loop_active for a loop session; outcome rules for sessions without a parent are unchanged. (decision: D4, round 1) (evidence: runner/catalog.go; runner/summarizer.go) (source: request)
- A child whose outcome is trivial still sends no child_summary, and the existing Job wake message to the parent is unchanged. (decision: D5, round 1) (evidence: runner/summarizer.go; runner/serve.go) (source: request)

## Source comparison
- Repeated `child_summary` with `outcome=accomplished` while the job is `running`: addressed by D1, D2, D4 and the first scenario.
- `@factory` `job-2121ef8ab1dd7457`, 5 messages, 11.4 KB: background evidence of the defect, reproduced by the first scenario with a local job; no live host is touched.
- "child session or job has actually finished or exited": D1 says which of the two decides; the job decides when there is one.
- "notify the parent once on terminal completion": D2, D3; terminal completion includes a failed job.

## Tests
- A child of a queued, running or unreachable job is not reported and not marked accomplished: add a test in `runner/catalog_test.go` that summarizes such a child several times (integration)
- A child without a job is reported only after its session has exited: add a test in `runner/catalog_test.go` (integration)
- The parent gets one report when a job finishes or fails, even with no new transcript: add a test in `runner/serve_test.go` or the nearest existing runner test of `ProcessWakes` (integration)
- The whole flow through `rel job run` and `rel sessions summarize`: the scenarios of this Intent (scenario)
- Digest format, byte bound and parent wake are unchanged: `TestChildSummaryDigestAndParentDelivery` and the other `TestChildSummaryDigest` tests in `runner/catalog_test.go` (existing)

## Feasibility
- none
