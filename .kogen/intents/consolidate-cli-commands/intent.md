# Consolidate overlapping CLI commands

Slug: consolidate-cli-commands
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### Consolidate overlapping CLI commands

### Problem

Top-level help currently exposes duplicate overlapping command groups (`session` alongside `sessions`, `commitment` alongside `promise`, and `message` alongside `inbox` and `handoff`), causing users and agents to burn turns probing `--help` to guess which command to call.

### Need

Keep ONE canonical top-level command per concept: keep `sessions` (folding `session` subcommands under `sessions`), keep `message` (folding `inbox` and `handoff` under `message`), and keep `commitment` (folding `promise` under `commitment`), update all internal references, tool descriptions, hooks, tests, and README quickstart in the same change, and remove the duplicate top-level commands completely (no legacy aliases).

### Acceptance

- Top-level `rel --help` lists exactly one command per concept (no duplicate `session`/`sessions`, `commitment`/`promise`, or `message`/`inbox`/`handoff` pairs).
- All subcommands previously split across the duplicate pairs work under their single canonical parent command (listing, finding, showing, starting/resuming/stopping sessions; sending/reading/handing-off messages; recording/listing commitments).
- Every example in the README and generated hook commands invokes only canonical commands and passes end-to-end tests.
