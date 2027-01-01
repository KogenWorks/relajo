# Serve cached fleet and host reads

Slug: serve-cached-fleet-and-hosts
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### Serve cached fleet and host reads

### Problem
`rel fleet`, `rel host list`, and `rel capability list` block for 3.3-3.5s per call because they run live SSH probes on every read.

### Need
Serve cached host and capability state by default on read commands, with `--refresh` when live probing is requested.

### Acceptance
1. `rel fleet`, `rel host list`, and `rel capability list` return cached state without opening SSH connections.
2. Passing `--refresh` performs a live probe.
