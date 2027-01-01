# Quiet boot meter poll errors

Slug: quiet-boot-meter-poll-errors
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### Quiet boot meter poll errors

### Problem
Immediately after boot before the network is ready, `rel serve` logs multi-line tracebacks on remote SSH meter polls.

### Need
Log a single concise warning line and back off on transient network-unreachable meter failures.

### Acceptance
1. When a remote meter SSH poll fails with network unreachable, `rel serve` logs one concise line without a multi-line traceback.
