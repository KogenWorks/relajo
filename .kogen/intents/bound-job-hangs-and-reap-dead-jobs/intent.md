# Bound hung jobs and reap dead ones on startup

Slug: bound-job-hangs-and-reap-dead-jobs
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### Bound hung jobs and reap dead ones on startup

### Problem
When the background runner restarts after a crash, local jobs that were already dead stay marked as running until their lease expires (up to 60 seconds). In addition, a child job that hangs or ignores termination signals can keep running indefinitely and block the runner from shutting down cleanly.

### Need
- On startup, immediately mark any local running job whose process is no longer alive as failed, without waiting for its lease to expire.
- Enforce a generous hang guard on running jobs so a truly stuck job is terminated instead of running forever, while progressing jobs are not cut off.
- Bound the runner's shutdown drain so it waits briefly for active jobs to exit cleanly and then force-stops any remaining ones instead of hanging.

### Acceptance
1. If the runner is stopped and restarted while a previously running local job's process is already dead, that job is immediately marked failed on startup rather than staying in the running state until its lease expires.
2. If a job hangs without making progress past the hang guard, the runner terminates it and marks it failed, while a normal job that finishes before the guard completes normally.
3. If a running job ignores a graceful stop signal during runner shutdown, the runner force-stops it after the bounded drain window and exits cleanly.
