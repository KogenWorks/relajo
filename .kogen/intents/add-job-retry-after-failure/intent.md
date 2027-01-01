# Add rel job retry for failed jobs

Slug: add-job-retry-after-failure
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### Add rel job retry for failed jobs

### Problem
When a host reboot or crash marks a job `failed`, re-running it requires inspecting the database and re-typing the full prompt.

### Need
Add `rel job retry <id>` to re-queue a failed job with its original command, working directory, tier, and capability.

### Acceptance
1. Running `rel job retry <failed-id>` creates a new queued job with the same parameters and prints its new job ID.
