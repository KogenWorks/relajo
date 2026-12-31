# Complete first-run onboarding and quickstart

Slug: complete-first-run-onboarding
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### Complete first-run onboarding and quickstart

### Problem

The public project overview and root CLI help still say Relajo is for "coding agent sessions" and claim it is "not ready for use. There is nothing to install yet." with no quickstart. First-run setup is fragmented: `rel init` only writes default configuration and probes host capabilities, leaving new users to manually install hooks per harness, manually edit harness MCP configuration files, and manually run an initial session scan.

### Need

1. Update the public project overview and root CLI description to accurately describe Relajo as a local-first tool for running, delegating, and tracking AI agent sessions across harnesses and the user's own machines (not limited to coding), replace the "not ready for use / nothing to install yet" wording with an honest early-stage notice, and document a concise 3-step quickstart (install from source, run `rel init`, verify with `rel sessions list` and a normal interactive harness chat, plus optional multi-host configuration).
2. Extend `rel init` so one command completes safe-by-default first-run setup: detects installed supported harnesses and host capabilities, writes safe default configuration without overwriting existing customized configuration, backs up modified harness config files, wires harness hooks and MCP server registration for detected harnesses while preserving unrelated existing hooks and MCP entries, runs an initial session scan, and prints a concise pass/fail readiness summary. Support `--dry-run` to preview all planned changes without mutating files, and ensure repeated runs are idempotent.
3. Out of scope: CLI command consolidation (`session` vs `sessions`, `commitment` vs `promise`, `message` vs `inbox` vs `handoff`) stays unchanged in this item so existing callers and hooks are not broken.

### Acceptance

1. The public project overview and `rel --help` describe general AI agent sessions across harnesses and machines (no "coding agent sessions" or "nothing to install yet"), include an honest early-stage caveat, and show the 3-step quickstart.
2. `rel init --dry-run` in a clean temporary home directory with stubbed harness binaries and configs reports planned configuration, hook, MCP, and scan actions without creating or modifying any files.
3. `rel init` in a temporary home directory containing pre-existing unrelated harness hooks and MCP servers writes safe defaults and host probe results, creates backups of modified harness configs, installs Relajo hooks and registers the Relajo MCP server for detected harnesses while preserving all unrelated hooks and MCP entries, indexes sessions, and prints a pass/fail summary.
4. Re-running `rel init` in the same temporary home directory is idempotent: zero duplicate hook or MCP entries, and existing customized Relajo configuration values are preserved.
5. When a supported harness is absent in the temporary home directory or `PATH`, `rel init` skips wiring that harness cleanly (exits 0) and marks it not detected in the summary.
