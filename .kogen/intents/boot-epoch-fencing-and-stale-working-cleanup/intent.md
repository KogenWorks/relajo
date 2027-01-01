# Fence pre-boot jobs and clear dead sessions

Slug: boot-epoch-fencing-and-stale-working-cleanup
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### Fence pre-boot jobs and clear dead sessions
### Problem
After a host reboots, the background daemon relies only on process-ID checks for jobs and leaves dozens of dead sessions marked as working (plus large uncheckpointed SQLite WAL files).
### Need
On daemon startup after a reboot, immediately fence any pre-boot jobs by OS boot session, reset sessions whose processes are gone from working to an inactive state, and checkpoint the database WAL so rebooted hosts recover cleanly with accurate session status.
### Acceptance
1. On daemon startup after a host reboot, any job from a prior OS boot session is fenced immediately without relying solely on PID checks.
2. Dead sessions whose processes are gone are reset from working to an inactive state.
3. The database WAL is checkpointed cleanly on startup.
