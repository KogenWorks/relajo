# Bound message list default output

Slug: bound-message-list-default-output
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### Bound message list default output
### Problem
Listing messages prints every historical message in full with no limit, growing past 5 KB and filling caller context.
### Need
Bound default message list output to recent messages with short previews and add --limit and --full flags for reading complete messages.
### Acceptance
1. Default rel message list stays within 1,500 bytes by showing recent messages with short previews.
2. Passing --full or --limit returns complete message bodies.
