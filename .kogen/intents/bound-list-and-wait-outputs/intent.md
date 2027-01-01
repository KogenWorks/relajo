# Bound default list and wait output sizes

Slug: bound-list-and-wait-outputs
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### Bound default list and wait output sizes

### Problem
Running `rel sessions list`, `rel sessions find`, `rel job list`, `rel fleet`, `rel job wait`, and `relajo_status` without explicit limits dumps unbounded output into the caller's context. In 48 hours of transcripts, `rel sessions find claude` returned 12.3 MB (8,437 lines), `rel sessions list` returned 3.05 MB (13,063 lines), `rel job list` returned 246 KB (60 jobs with full inline results), and `relajo_status` averaged 2,040 bytes across 96 calls.

### Need
Default every list and search command to a compact page size (for example, 20 items) and truncate inline job results in `rel job list`, `rel job wait`, and `relajo_status` while pointing to the full output or allowing an explicit flag to opt into full output.

### Acceptance
- Running `rel sessions list` or `rel sessions find <query>` without `--limit` returns at most 20 rows and indicates when more matches exist.
- Running `rel job list` without `--full` omits or truncates long job results to a short preview and prints the path or command to read the full result.
- Running `rel job wait <job-id>` or `relajo_status` on a job whose result exceeds the inline preview limit returns a bounded summary plus the path to the full output.
- Passing `--limit <n>` or `--full` overrides the default cap when the caller explicitly requests more data.
