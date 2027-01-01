# Poll remote jobs without truncation

Slug: poll-remote-jobs-by-id-newest-first
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### Poll remote jobs without truncation

### Problem
Dispatching a remote `--host` job and running `rel job wait` times out even after the remote host finishes it, because remote polling reads default bounded `rel job list` which omits newer jobs once a host has more than 20 historical jobs.

### Need
Remote job polling must observe all requested/active remote jobs regardless of how many historical jobs exist on the remote host, and bounded `rel job list` should return newest jobs first.

### Acceptance
1. When a remote host already has 30 older finished jobs and a new job is dispatched to it, `rel job wait <new-id>` observes its completion promptly.
2. Bounded `rel job list` returns the newest jobs first.
