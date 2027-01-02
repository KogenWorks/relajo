# Fall back to CLI default on empty-model resume

Slug: fallback-cli-default-empty-model-resume
Model: not applicable — the change only alters which arguments a resume command gets
Acceptance:
- .kogen/intents/fallback-cli-default-empty-model-resume/acceptance.feature
- features/steps/fallback-cli-default-empty-model-resume__steps.js

When a session with no stored model is resumed headlessly (including `--then-notify` wakes) and the cheap tier does not configure its harness, resume it on the harness CLI default instead of failing with `no model configured`. This replaces that error on resume only. A stored model, a `--model` value and a matching cheap tier model are used as before.

The model selection for resumes is `SelectModel` in `runner/command.go`. The `--model` flag help of `rel sessions resume` (`cmd/rel/main.go`) and `rel sessions retry` (`cmd/rel/sessions_cmd.go`) says what happens when neither a stored nor a cheap tier model exists.

## Decisions
- A headless resume of a session with no stored model keeps using the [tiers.cheap] model when that tier configures the session's harness; otherwise it passes no model flag, so the harness CLI default applies, and does not fail. The effort argument is unchanged. (decision: D1, round 1) (constraint: No model name is taken from another harness or another tier) (evidence: runner/command.go; runner/launch.go; runner/config.go) (source: request)
- The fallback applies to every headless resume that selects its model this way: sessions resume --message, message and --then-notify wakes, rel serve job wakes and pings, and sessions retry when it resumes, for claude, codex and agy. (decision: D2, round 1) (evidence: runner/command.go; runner/wake.go; runner/serve.go; runner/catalog.go) (source: request)
- Starting a new session is not a resume and keeps its current model rules, including the fresh session rel serve starts for a finished job whose parent's cache expired, which still needs a cheap tier when the parent has no stored model. (decision: D3, round 1) (evidence: runner/serve.go; runner/wake.go; cmd/rel/sessions_cmd.go) (assumption: confirm that the fresh session rel serve starts for a finished job of a cache-expired parent stays outside this change) (source: request)

## Source comparison
- Headless resume with no stored model and no matching cheap tier uses the CLI default: addressed (D1, D2; the claude and codex scenarios).
- `--then-notify` wakes: addressed (D2; the handoff scenario).
- Unit test for empty-model resume on claude/codex with no matching cheap tier: addressed (Tests).

## Tests
- An empty-model headless resume on claude and codex with a cheap tier for another harness only carries no model flag and does not fail: add those two cases to the resume model selection tests in `runner/runner_test.go` (unit)
- A matching cheap tier model is still used on an empty-model resume: `TestResumeCommandModelSelection` in `runner/runner_test.go` (existing)
- A `--then-notify` wake of a session with no stored model resumes it without a model: the handoff scenario in `acceptance.feature` (scenario)

## Feasibility
- none
