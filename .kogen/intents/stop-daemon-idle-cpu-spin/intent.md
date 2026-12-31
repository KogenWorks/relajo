# Stop daemon idle CPU spin on large catalogs

Slug: stop-daemon-idle-cpu-spin
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### Stop daemon idle CPU spin on large catalogs

Slug: stop-daemon-idle-cpu-spin

### Problem

The background service daemon burns >120% CPU continuously while idle on machines with large session catalogs by scanning the entire catalog every tick.

### Need

- Inspect only sessions with unfinished jobs or active child workers rather than scanning the entire session catalog every tick.
- Run idle-ping and worker-health checks on a sensible periodic cadence instead of many times per second.
- Preserve prompt pickup of newly queued jobs, parent wake notifications, idle pings for sessions with unfinished jobs, and stuck-worker detection.

### Acceptance

- Synthetic Build-host check seeding a database with 5,000 historical sessions and 0 running jobs runs the daemon over multiple ticks and verifies idle work stays bounded without full-catalog scans per tick.
- Synthetic Build-host checks verify newly queued jobs still dispatch promptly, sessions with unfinished jobs still receive idle pings when due, and stuck child workers still trigger stuck notifications.
