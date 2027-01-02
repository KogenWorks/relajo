# Bound child summary digests to 600 bytes

Slug: bound-child-summary-digest-size
Model: not applicable — the change only formats one message from data already recorded.
Acceptance:
- .kogen/intents/bound-child-summary-digest-size/acceptance.feature
- features/steps/bound-child-summary-digest-size__steps.js

Keep child summary digests compact and bounded. Each `child_summary` message echoes the full user prompt and accumulated intermediate assistant progress lines plus raw pointers, which inflates the parent orchestrator's hook context. Omit the parent's own prompt and superseded intermediate turns from `child_summary`, keep only the child's final status/outcome and key pointers, and bound total digest size to at most 600 bytes.

Only the body of `child_summary` changes (`FormatChildSummaryDigest` in `runner/catalog.go`). The stored session summary and pointers, and what `rel sessions show`, `find` and `retry` do with them, stay as they are. Who receives the digest and when it wakes the parent also stay.

## Decisions
- Omit the parent's own prompt and superseded intermediate turns from `child_summary`: the parent's own prompt is every user turn of the child, first and follow-up, and a superseded intermediate turn is every assistant turn before the last one. (evidence: runner/summarizer.go) (source: request)
- Keep only the child's final status/outcome and key pointers: the digest is the existing header line with session id, outcome and harness, then the last assistant message of the child's transcript, then the `Pointers:` line. (evidence: runner/catalog.go) (source: request)
- The final message is read from the transcript, not from the stored summary, because the local summarizer stops at eight parts and so can miss the last turn. (evidence: runner/summarizer.go) (source: request)
- When the transcript cannot be read or holds no assistant text, the status is the stored summary without its `User: ` lines and with only the last of its `Assistant: ` lines; other summary lines are kept. (evidence: runner/summarizer.go; runner/catalog_test.go) (source: request)
- Bound total digest size to at most 600 bytes: the limit counts the bytes of the whole message body, including header and pointers. A long status is shortened from its end on a character boundary, so that it leaves room for pointers. (assumption: the start of a long final answer is the part worth keeping) (source: request)
- Key pointers are the stored pointers in their stored order, each one whole; those that no longer fit are left out. (assumption: no other ranking of pointers is wanted) (source: request)
- The existing limit of ten digest lines stays. (evidence: runner/catalog_test.go) (source: request)

## Source comparison
- Omit the parent's own prompt and superseded intermediate turns: addressed by the first scenario.
- Keep only the final status/outcome and key pointers: addressed by both scenarios.
- At most 600 bytes: addressed by both scenarios.
- The observed size of about 2.9-3.1 KB per message is background, not a requirement.
- `child_summary` message kind: unchanged.

## Tests
- `child_summary` holds no user turn and no superseded assistant turn, and carries the last assistant message of the transcript even after more turns than the stored summary keeps: new digest test in runner/catalog_test.go (integration)
- The digest is at most 600 bytes of valid UTF-8 and lists only whole pointers: new digest test in runner/catalog_test.go (unit)
- Without a transcript, the stored summary is used without user lines and superseded assistant lines: new digest test in runner/catalog_test.go (unit)
- Header, outcome, commit pointer, line limit and parent delivery: TestChildSummaryDigestAndParentDelivery (existing)

## Feasibility
- none
