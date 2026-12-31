# Make fleet snapshot fast and newest-first

Slug: make-fleet-snapshot-fast-and-newest-first
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### Make fleet snapshot fast and newest-first

Slug: make-fleet-snapshot-fast-and-newest-first

### Problem

On hosts with thousands of scanned or synced historical sessions, running the fleet snapshot CLI command or MCP tool takes over 20 seconds and dumps hundreds of months-old idle sessions sorted oldest-first (e.g., `age=1380h`), making the snapshot too slow and noisy for agents and operators.

### Need

- Make the fleet snapshot CLI command and MCP tool fast and compact even when the database holds thousands of historical sessions that were recently scanned or imported: determine session recency/activity from actual session activity rather than catalog scan/sync timestamps, avoid reading or parsing transcript files for old inactive sessions, and keep the tree bounded to genuinely active sessions/jobs plus a small recent set.
- Order nodes in the fleet tree with active and newest sessions/jobs first (smallest age first) instead of oldest-first, while preserving parent-to-child nesting.
- Keep host/capability/tier/meter reporting, remote host aggregation, unreachable-host handling, and text/JSONL output formats unchanged.

### Acceptance

- Synthetic Build-host check seeding thousands of old historical sessions (with old start/activity timestamps and recent catalog update timestamps, plus transcript files on disk) alongside active and recent jobs/sessions verifies that the fleet CLI command and MCP tool finish rapidly without scanning old transcripts, exclude the stale historical sessions from the tree, and list active/newest nodes first (smallest age first) rather than oldest-first.
- Synthetic Build-host check verifies parent-to-child nesting, hosts/capabilities/tiers/meters, unreachable remote host reporting, and text/JSONL output remain unchanged.
