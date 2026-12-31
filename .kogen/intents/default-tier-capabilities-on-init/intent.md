# Default tier capabilities on setup and load

Slug: default-tier-capabilities-on-init
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### Default tier capabilities on setup and load

Slug: default-tier-capabilities-on-init

### Problem

Fresh or minimal configurations fail worker dispatch unless every tier explicitly sets a capability and each harness capability is manually registered in the local database.

### Need

- Default an omitted tier capability from the tier's configured harness when loading configuration.
- Have initial setup automatically register default capabilities for configured harnesses in the local database with sensible concurrency defaults, while preserving user-customized limits on re-run.

### Acceptance

- Loading a configuration that omits a tier capability succeeds and dispatches a stub worker using the tier's harness.
- Running initial setup on a fresh database registers default harness capabilities so a default-tier worker dispatches immediately.
- Re-running initial setup on an existing database keeps custom capability limits intact.
