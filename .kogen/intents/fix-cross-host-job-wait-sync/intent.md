# Fix cross-host job wait sync

Slug: fix-cross-host-job-wait-sync
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### Fix cross-host job wait sync

### Problem
`rel job wait` on the dispatching host reports remote `--host` jobs as `queued` indefinitely even after the remote host finishes them.

### Need
`rel job wait` and `rel job list` must observe remote host completion status.

### Acceptance
1. Dispatching a job to a remote `--host` and running `rel job wait <id>` exits when the remote host finishes the job.
