# Omit empty job error paths

Slug: omit-empty-job-error-paths
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### Omit empty job error paths

### Problem
`rel job wait` and `relajo_status` emit `error_path=...` even when `error.txt` is 0 bytes, and `answer_path=...` even when the result is not truncated (~25-40 wasted tokens per ended job).

### Need
Only emit `error_path` when the error file is non-empty, and `answer_path` when the result is truncated.

### Acceptance
1. A successful job with no stderr does not print `error_path=` in `rel job wait`.
2. A short untruncated result does not print `answer_path=`.
