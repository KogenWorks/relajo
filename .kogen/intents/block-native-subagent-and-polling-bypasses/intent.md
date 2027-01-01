# Block native subagent and polling bypasses

Slug: block-native-subagent-and-polling-bypasses
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### Block native subagent and polling bypasses
### Problem
Interactive orchestrators routinely bypass Relajo's quota-aware routing and wait mechanism by spawning native subagents, running direct raw harness worker scripts, or running sleep polling loops.
### Need
In orchestrator mode, block native subagent spawns, direct raw worker-CLI invocations, and shell sleep polling loops with a short redirect telling the agent to use Relajo's spawn and wait tools.
### Acceptance
1. In orchestrator mode, native subagent spawns, direct raw worker-CLI invocations, and shell sleep polling loops are blocked with a short redirect to Relajo's spawn and wait tools.
2. Non-orchestrator (direct) mode remains unblocked.
