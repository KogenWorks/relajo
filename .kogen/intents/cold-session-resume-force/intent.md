# Allow force-resuming cold sessions

Slug: cold-session-resume-force
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### Allow force-resuming cold sessions
### Problem
Running rel sessions resume on an older session whose prompt cache expired over 60 minutes ago fails with an error and gives no way for a human to open it anyway, forcing fallback to raw harness commands.
### Need
Add a --force flag to rel sessions resume that opens the cold session when explicitly requested while keeping the default safety check intact.
### Acceptance
1. rel sessions resume without --force continues to reject sessions whose prompt cache expired over 60 minutes ago.
2. rel sessions resume --force opens the cold session without error.
