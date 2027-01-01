# Skip SSH alias refresh on sessions list

Slug: skip-ssh-alias-refresh-on-sessions-list
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### Skip SSH alias refresh on sessions list

### Problem
`rel sessions list` (1,846 ms) and `relajo_sessions` (1,741 ms) still take ~1.8s because listing sessions triggers a live remote SSH alias refresh on every call.

### Need
Read cached local aliases by default when listing sessions, refreshing remote aliases in the background or on explicit `--refresh`.

### Acceptance
1. Listing sessions reads local cached aliases without opening an SSH connection.
2. Passing `--refresh` refreshes remote aliases.
