# Rename relay to relajo and coordinate relay.env

Slug: relajo-rename-relay-to-relajo
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### Rename relay to relajo and coordinate relay.env

### Problem
`KogenWorks/relajo` is already renamed on GitHub (`go.mod` uses `module github.com/KogenWorks/relajo`), while active Studio queue items and local coordination configs still refer to `relay` and `relay.env`.

### Need
Complete the `relay` -> `relajo` rename in configuration, scripts, and documentation, and coordinate migrating `relay.env` callers to the new name without breaking running sessions.

### Acceptance
1. Remaining `relay` references in `relajo` scripts, docs, and env loading are updated to `relajo`.
2. `relay.env` transition is documented and verified against active callers.
3. `go test ./...` passes.
