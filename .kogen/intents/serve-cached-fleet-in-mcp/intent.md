# Serve cached fleet in relajo_fleet MCP

Slug: serve-cached-fleet-in-mcp
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### Serve cached fleet in relajo_fleet MCP

### Problem
`relajo_fleet` MCP still takes 3,295 ms because it performs live remote SSH probing by default even though `rel fleet` switched to cached reads.

### Need
Default `relajo_fleet` MCP to cached fleet reads, with an optional `refresh: true` parameter when live SSH probing is requested.

### Acceptance
1. Calling `relajo_fleet` with no arguments returns cached fleet state without invoking SSH.
2. Passing `refresh: true` performs a live probe.
