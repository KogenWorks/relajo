# Bound fleet command output

Slug: bound-fleet-output
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### Bound fleet command output

### Problem
`rel fleet` emits 133 KB and `rel fleet --jsonl` emits 218 KB (~54k tokens), filling orchestrator context windows.

### Need
Bound default `rel fleet` output to active/recent items under 16 KB, with `--full` for complete output.

### Acceptance
1. `rel fleet` and `rel fleet --jsonl` default to compact bounded output.
2. Passing `--full` returns the complete fleet output.
