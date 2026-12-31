# Auto-discover host capabilities during setup

Slug: host-capability-setup
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### Auto-discover host capabilities during setup
Depends-on: rel-blind-review-4

### Problem
Different users run different agent CLIs, local model servers, and browser automation setups across different machines. Hardcoding one owner's capabilities breaks portability, and global capability names collide across hosts when multiple machines share a workspace or queue.

### Need
Provide host capability discovery during setup and on-demand probing (`rel init` and `rel host probe`) that inspects the current machine and saves a single refreshed hardware and capability snapshot. The snapshot records operating system, CPU architecture, CPU core count, total memory, free disk space on the work volume, installed agent CLIs that execute cleanly, and reachable local model or browser runtimes verified via live health or reachability checks rather than binary presence alone.

Scope concurrency-limited capabilities per host by combining auto-detected runtimes—defaulting serialized heavy runtimes to a concurrency limit of 1—with user-defined policy capabilities from user configuration. Treat volatile host measurements such as free memory, free disk space, and active local model memory load as live checks at dispatch time rather than storing high-frequency telemetry. Defer or refuse local heavy work when live measurements fall below configured headroom floors, returning a clear reason and recording only the refusal event.

### Acceptance
- Probing a host with both healthy and unhealthy stubbed tool binaries records only the healthy, reachable capabilities and overwrites the single host snapshot rather than appending duplicate snapshots.
- Two hosts declaring the same capability name with different concurrency limits operate independently without colliding or overwriting each other's limits.
- Dispatching local heavy work when simulated free disk space or free memory is below the configured floor rejects or defers the job cleanly with an explicit reason and records zero per-second telemetry rows.
- Running setup with default configuration succeeds with zero owner-specific capability names baked in.
