# Route a worker tier across a candidate pool

Slug: route-tier-across-candidate-pool
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### Route a worker tier across a candidate pool

Slug: route-tier-across-candidate-pool
Depends-on: poll-meters-for-all-configured-accounts

### Problem

Each configured worker tier currently binds to a single harness and model, so users cannot define a role-based tier (such as general coding/research work) that automatically spends whichever eligible harness/account resets soonest while keeping another role-based tier (such as writing) locked to a single allowed model family.

### Need

- Allow a configured worker tier to optionally specify an ordered list of candidate `(harness, model, effort, capability)` entries in addition to the existing single-candidate tier syntax.
- When spawning a job on a multi-candidate tier, select among eligible candidates whose harness/account has available quota and capability, preferring the candidate with the earliest upcoming weekly reset (using candidate order to break ties or when reset times are unavailable), and fail over cleanly if one candidate is blocked by quota floors or missing capability.
- Never select a harness or model outside the tier's listed candidates (preserving strict exclusions for single-candidate or restricted role tiers), and show candidate pools clearly in fleet inspection output.
- Keep existing single-candidate tier configs, default tier selection, and all other commands unchanged.

### Acceptance

- Synthetic Build-host check with a multi-candidate tier (two different harnesses with seeded usage readings) verifies dispatch chooses the candidate whose weekly window resets sooner, fails over to the second candidate when the first is below quota floor, and preserves candidate order on ties/missing resets.
- Synthetic Build-host check with a single-candidate restricted tier verifies dispatch never falls over to an unlisted harness even when the listed candidate is blocked by quota (instead waiting/reporting clearly).
- Synthetic Build-host check verifies existing single-candidate configs and fleet output continue working unchanged.
