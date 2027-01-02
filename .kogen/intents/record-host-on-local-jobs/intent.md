# Record the host on local jobs

Slug: record-host-on-local-jobs
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### Record the host on local jobs

### Problem
Local jobs show a blank host, so the job list cannot show where they ran.

### Need
Every job shows the machine it ran on, including local jobs.

### Acceptance
1. Start a local job; the job list shows this machine's name in the host column.
2. Start a job on a remote host; the job still shows that host's name.
