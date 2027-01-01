# Default interactive sessions to orchestrator mode

Slug: interactive-session-open-defaults
Model: not applicable — a flag default, an error message and help text add no state
Acceptance:
- .kogen/intents/interactive-session-open-defaults/acceptance.feature
- features/steps/interactive-session-open-defaults__steps.js

`rel sessions open <harness>` works without `--mode` and then opens an orchestrator session. `rel sessions start` without a prompt fails with a message that points to `rel sessions open`. The quickstart in the top-level help (`rel --help`) shows how to open an interactive session. Update the `Interactive sessions` section of `README.md` to say that `--mode` defaults to `orchestrator`.

The requirement to pass `--mode` is removed. Explicit `--mode orchestrator` and `--mode direct` behave as before, as does `rel sessions start` with a prompt.

## Decisions
- `--mode` of `rel sessions open` defaults to `orchestrator`, is no longer required, and is shown as optional in the command usage line. (evidence: cmd/rel/open_cmd.go) (source: request)
- `rel sessions start` without a prompt still exits nonzero and starts nothing; its error says a prompt is required and names `rel sessions open <harness>` with the harness the user gave. (assumption: the pointer is an error message and no session is opened automatically) (source: request)
- `rel sessions start` with no arguments at all gives the same error with `<claude|codex|agy>` in place of the harness. (assumption: a missing harness gets the same pointer) (source: request)
- The top-level quickstart help is the `Quickstart:` text of the root command; it gains the example `rel sessions open claude`. (evidence: cmd/rel/main.go) (source: request)

## Source comparison
- Default `--mode` to orchestrator: addressed by the first scenario.
- Point users to the interactive open command when starting a session without a prompt: addressed by the second scenario.
- Show how to open an interactive session in the top-level quickstart help: addressed by the third scenario.

## Tests
- `sessions open` without `--mode` uses orchestrator and an explicit direct mode stays direct: add a test in `cmd/rel` that previews both with `--print` (integration)
- `sessions start` without a prompt points to `rel sessions open`: add a test in `cmd/rel` of the exit status and output (integration)
- The root help quickstart shows `rel sessions open`: add a test in `cmd/rel` of the help output (integration)

## Feasibility
- none
