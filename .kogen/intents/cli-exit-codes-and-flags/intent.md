# Return real exit codes and standard CLI flags

Slug: cli-exit-codes-and-flags
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### Return real exit codes and standard CLI flags

### Problem
`rel job wait` exits with code 0 even when the waited job fails or times out, forcing callers to parse stdout text to detect failures. In addition, `rel --version` fails with an unknown-flag error, and `--json` is rejected on `rel fleet`, `rel sessions list`, and `rel job list`.

### Need
Make `rel job wait` return a non-zero exit code when a job fails or times out, support `rel --version` as an alias for `rel version`, and accept `--json` on `rel fleet`, `rel sessions list`, and `rel job list`.

### Acceptance
- Running `rel job wait <failed-job-id>` prints the failure summary and exits with a non-zero exit code.
- Running `rel job wait <running-job-id>` with a short timeout prints the timeout message and exits with a non-zero exit code.
- Running `rel --version` prints the same version output as `rel version` and exits with code 0.
- Running `rel fleet --json`, `rel sessions list --json`, and `rel job list --json` outputs valid JSON and exits with code 0.
