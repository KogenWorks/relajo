# Skip full ps and dup config in hook

Slug: fast-hook-skip-ps-and-dup-config
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### Skip full ps and dup config in hook

### Problem
`rel hook run` (11.5-12.6 ms) exceeds the 10 ms hot-path hook ceiling because pre-tool hooks inspect the entire system process table even when the session role is already known, and post-tool hooks parse configuration twice.

### Need
Reuse known session or environment role on pre-tool hooks without spawning a full process-table scan, and load configuration at most once per hook invocation.

### Acceptance
1. Pre-tool hooks with an already-known role complete without scanning system processes.
2. Post-tool hooks behave identically while reading config once.
