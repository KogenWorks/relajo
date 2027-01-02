# Respect worker status in child outcome

Slug: respect-worker-status-in-child-outcome
Model: not applicable — the outcome is derived from the child's final output on each summarizer pass; no new state or transition is added
Acceptance:
- .kogen/intents/respect-worker-status-in-child-outcome/acceptance.feature
- features/steps/respect-worker-status-in-child-outcome__steps.js

When a worker explicitly reports `status: blocked` or `status: partial` in its final output, the child session outcome is `blocked` or `partial` instead of defaulting to `accomplished`. The parent's child summary shows that outcome. Other child outcomes and sessions without a parent behave as before.

## Decisions
- The final output is the last assistant message of the child session transcript, and earlier messages do not decide the reported status. (decision: D1, round 1) (evidence: runner/catalog.go; runner/summarizer.go) (source: request)
- A child that reports `blocked` or `partial` gets that outcome and its child summary also when it has fewer than two user turns, instead of `trivial`; a pass made before such a child's job ends records `running`, so the report is still sent when the job ends. (decision: D4, round 1) (evidence: runner/summarizer.go; runner/serve.go) (assumption: one-prompt workers are meant to be covered, so their parent now receives a child summary for a blocked or partial report) (source: request)
- When a worker explicitly reports `status: blocked` or `status: partial` in its final output, classify the child session outcome as `blocked` or `partial`, whatever the summarizer proposes and whether the job's checks passed or failed. (decision: D5, round 1) (evidence: runner/catalog.go; runner/hooks.go) (revises: D3 because the request sets no exception for failed checks) (source: request)
- An explicit report is a status line of the reply shape, `status: blocked` or `status: partial`, in the final output; a mention of those words inside a sentence is not a report. (decision: D6, round 3) (evidence: README.md)  (revises: D2 because the request does not say which of several status lines decides, so no such rule is imposed) (assumption: the reply shape's status line is the only explicit form of a report) (source: request)
- A worker explicitly reports a status when the first line of the final output that starts with `status:` (surrounding whitespace ignored) has the value `blocked` or `partial`; a mention of `status: blocked` or `status: partial` inside another line does not count. (decision: D2, round 1) (evidence: README.md) (assumption: the reply shape's status line is the only explicit form of a report) (source: request)

## Source comparison
- `status: blocked` gives `blocked` and `status: partial` gives `partial`: addressed by D5 and D6 and by both acceptance scenarios.
- "instead of defaulting to `accomplished`": addressed by D5; a child without such a report keeps `accomplished` as shown by the `done` and mention rows of the second scenario.
- "final output" and "explicitly reports": made precise by D1 and D6.
- Nothing in the request is omitted or superseded.

## Tests
- A child's final output reporting blocked or partial sets that outcome, also with one user turn and with failed checks, while mentions inside a sentence and earlier messages do not: table-driven test in runner/catalog_test.go (integration)
- A one-prompt job child that reports blocked or partial, with a passing or failing check, is reported to its parent once the job ends: the acceptance journey (scenario)
- A running child stays running and a child without a reported status keeps its outcome: the child tests in runner/catalog_test.go (existing)
- none: the change handles one child session per summarizer pass and adds no operation over a collection

## Feasibility
- none
