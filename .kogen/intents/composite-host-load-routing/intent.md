# Route jobs by cached host load, RTT, and quota

Slug: composite-host-load-routing
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### Route jobs by cached host load, RTT, and quota

### Problem
Automatic job dispatch does not balance across hosts using live load, free memory, SSH round-trip time, and account quota headroom. In a live 5-host probe, one host carried 12 active workers with only ~56 MB free memory while another had 2 active workers and >5 GB free memory, and probing all hosts synchronously on every spawn adds multi-second latency.

### Need
Cache lightweight host snapshots (load, free memory, active workers, RTT) and score eligible hosts using a composite of load, memory pressure, RTT, and quota headroom when routing jobs.

### Acceptance
- Dispatching a job when two eligible hosts exist selects the host with lower load and healthier free memory rather than overloading a saturated host.
- Dispatching a job uses cached host snapshots when fresh instead of running synchronous SSH probes to every host on each spawn.
- Tasks requiring a specific local checkout or OS capability only consider hosts that advertise that capability.
