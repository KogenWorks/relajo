# Add living spec with Gherkin and Quint

Slug: relajo-add-living-spec-gherkin-quint
Model: not applicable — the change adds a specification folder and a check script and changes no product state
Acceptance:
- .kogen/intents/relajo-add-living-spec-gherkin-quint/acceptance.feature
- features/steps/relajo-add-living-spec-gherkin-quint__steps.js

This change edits protected file .kogen/project.yaml: add a spec check that runs sh spec/check.sh.

`KogenWorks/relajo` has no `spec/` directory, no `.feature` file and no `.qnt` model on `main`, and no living-spec check. `KogenWorks/kogen` (via `test/suite.sh`) and `KogenWorks/studio` (via `make check`) already run `spec/check.sh`. Add a minimal, self-contained `spec/` directory to `relajo`:

- `spec/README.md`: how to run `sh spec/check.sh` and what the features and the Quint model cover.
- `spec/features/*.feature`: Gherkin for core behavior already implemented under `runner/` (worker run lifecycle, session handoffs, guardrail events).
- `spec/quint/*.qnt`: a model of the runner/session lifecycle with at least one safety invariant and tests.
- `spec/check.sh`: resolve the three tools as described under "Tool resolution", parse the feature files with `@cucumber/gherkin`, and run Quint `test` and `run` with deterministic seeds. The request names `studio/spec/check.sh` as the pattern; everything needed from it is stated here.
- `.kogen/project.yaml`: add a `checks` entry with name `spec` and run `sh spec/check.sh`.

The existing checks `format`, `compile`, `vet`, `test` and `release-config` stay as they are and continue to pass. Keep the model and features small so the check finishes quickly and deterministically. Add no npm package and do not modify `go.mod` or `go.sum`. No runner behavior changes.

## Tool resolution

`spec/check.sh` uses `KOGEN_NODE` (the Node executable), `KOGEN_CUCUMBER` (a `node_modules` directory holding `@cucumber/gherkin`) and `KOGEN_QUINT` (the Quint command-line script, run with Node). A variable that is already set is used as is. When any of them is unset, the script looks for an installed Kogen root:

1. the `kogen` command on `PATH`, following symlinks: the parent of the directory that holds the resolved executable, when that directory contains a file `node-path`;
2. otherwise `$HOME/.local/lib/kogen`, when it contains `node-path`.

Inside that root, each unset variable gets:

- `KOGEN_NODE`: the content of the file `node-path`, which is the path of the Node executable;
- `KOGEN_CUCUMBER`: `lib/cucumber/node_modules`;
- `KOGEN_QUINT`: `lib/quint/node_modules/@informalsystems/quint/dist/src/cli.js`.

When no root is found, or a resolved tool is missing, the script exits nonzero with a message on standard error naming what is missing.

## Decisions
- The feature files describe behavior the code already has and are parsed, not executed; no prose folder or traceability check is added. (evidence: runner/store.go; runner/handoffs.go; runner/hooks.go) (source: request)
- The check exits nonzero when a feature file does not parse, when there is no feature file, or when a Quint test or run fails. (source: request)
- Quint `test` and `run` use fixed seeds, and `run` checks a safety invariant. (source: request)
- The model describes what the code does: the capability limit on running local jobs, a job ending once, requeue of expired idempotent jobs, one parent wake per job and one completion per handoff. (evidence: runner/store.go; runner/serve.go; runner/handoffs.go) (source: request)
- The new `spec` entry is added to the checks and no other line of the project configuration changes. (evidence: .kogen/project.yaml) (source: request)

## Source comparison
- Spec directory, README, features, model, check script and project check: covered by the prose above and by acceptance.
- Tool resolution from the environment or an installed Kogen: stated under "Tool resolution". Prose traceability and witness checks of the Studio pattern are not requested and are left out.
- No new npm packages and unchanged `go.mod`/`go.sum`: a boundary stated above.
- Existing checks continue to pass: the configured checks run them; acceptance pins their entries.

## Tests
- The spec check passes on the delivered specification and runs seeded Quint tests and a seeded invariant run: acceptance scenario on a copy of spec/ (scenario)
- An unparsable feature file or a failing Quint command fails the check: acceptance scenarios (scenario)
- The tools are resolved from an installed Kogen when the variables are unset: acceptance scenarios (scenario)
- The project checks include spec beside the existing five: acceptance scenario (scenario)
- Runner behavior is unchanged: the existing Go tests under runner/ and cmd/rel (existing)

## Feasibility
- none
