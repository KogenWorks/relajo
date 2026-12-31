# Resolve models from configured tiers

Slug: use-configured-tiers-over-hardcoded-models
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### Resolve models from configured tiers

### Problem

Launching or reviewing without an explicit model falls back to hardcoded expensive model names. In addition, the spawn tool restricts tier selection to a fixed three-name list, which fails when user configuration defines custom tier names.

### Need

Resolve omitted model selections from user-configured tiers and defaults—preferring cheap configured models and accounts with remaining usage, or failing clearly if none is configured rather than falling back to hardcoded expensive models. Allow the spawn tool to accept any tier name defined in user configuration.

### Acceptance

- Launching or reviewing without specifying a model selects a cheap configured model from an account with remaining usage according to user configuration.
- Launching or reviewing without specifying a model when no suitable model or tier is configured fails with a clear error instead of falling back to a hardcoded expensive model.
- Invoking the spawn tool with a custom tier name defined in user configuration succeeds and resolves to that tier's configured model.
- Invoking the spawn tool with an unknown tier name not present in user configuration fails with a clear validation error.
