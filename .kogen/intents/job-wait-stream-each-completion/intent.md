# Report each job as soon as it finishes

Slug: job-wait-stream-each-completion
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### Report each job as soon as it finishes

### Problem
Waiting on several jobs prints nothing until every job has ended. Only the any option reports early, and it stops after the first job.

### Need
When I wait on several jobs, each job's status and final answer appears as soon as that job finishes, while the others keep running. Waiting on one job and the any option keep working as they do now.

### Acceptance
1. Start three jobs with different run times and wait on all three; the first finished job's result appears before the slowest job ends.
2. Each later finished job's result appears when it ends, without waiting for the rest.
3. The command exits only after all listed jobs have ended, with the same exit codes as today.
4. The any option still returns after the first job ends.
