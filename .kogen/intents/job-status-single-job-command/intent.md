# Show one job's status and details

Slug: job-status-single-job-command
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### Show one job's status and details

### Problem
Running the job status command with a job ID prints the help text instead of that job's status.

### Need
Running the job status command with one job ID shows that job's status and its details, such as host, exit code and result.

### Acceptance
1. Run the job status command with the ID of a finished job; it prints that job's status and details, not the help text.
2. Run it with the ID of a running job; it shows the running state.
3. Run it with an unknown ID; it prints a clear error.
