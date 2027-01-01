# Check all Quint models in relajo/spec/check.sh

Slug: check-all-quint-models
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### Check all Quint models in relajo/spec/check.sh

### Problem
`relajo` has 17 `.qnt` files in the repository, but `relajo/spec/check.sh` only tests and runs `spec/quint/runner.qnt`, leaving other Quint models unchecked by the offline spec gate.

### Need
Ensure `relajo/spec/check.sh` verifies every active `.qnt` model in `relajo` and removes any unused or stale `.qnt` files.

### Acceptance
1. Inventory all `.qnt` files in `relajo` and remove any unused or stale `.qnt` files no longer part of the contract.
2. Run `quint test` and safety checks for every active `.qnt` model in `relajo/spec/check.sh`.
3. `relajo/spec/check.sh` passes and covers every active `.qnt` model in the repository.
