# Classify subagent and headless sessions accurately

Slug: fix-sessions-scan-kind-classification
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### Classify subagent and headless sessions accurately
### Problem
Session scanning marks hundreds of single-turn native subagents and automated headless runs as interactive (or leaves their kind blank), polluting session lists and fleet views with hundreds of fake orchestrators.
### Need
Classify subagents and automated single-turn runs accurately as worker/automated sessions so interactive session lists show real human-driven orchestrators.
### Acceptance
1. rel sessions scan classifies single-turn native subagents and automated headless runs as worker/automated rather than interactive.
2. rel sessions list filtered to interactive sessions excludes those automated runs.
