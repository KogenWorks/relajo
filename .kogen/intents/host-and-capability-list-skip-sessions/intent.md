# Skip session catalog in host and cap list

Slug: host-and-capability-list-skip-sessions
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### Skip session catalog in host and cap list

### Problem
`rel host list` (1,139 ms) and `rel capability list` (1,157 ms) still take over 1.1 seconds even with cached remote hosts because they load the full 13k-session catalog despite not displaying sessions.

### Need
`rel host list` and `rel capability list` must read only host and capability records without loading session history.

### Acceptance
1. On a catalog with thousands of sessions, `rel host list` and `rel capability list` output the configured hosts and capabilities without scanning session records.
