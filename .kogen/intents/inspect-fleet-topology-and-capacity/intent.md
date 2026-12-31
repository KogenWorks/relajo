# Expose live fleet topology and capacity to agents

Slug: inspect-fleet-topology-and-capacity
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### Expose live fleet topology and capacity to agents

Slug: inspect-fleet-topology-and-capacity
Depends-on: fail-fast-invalid-worker-launches

### Problem

Orchestrator agents and operators have no single way to see live fleet state across hosts: they cannot inspect configured hosts and reachability, registered capabilities and slot availability (active vs maximum concurrency), configured worker tiers with their models and remaining quota/meter headroom, or the live parent-to-child orchestration tree (with host, tier, model, capability, status, wait reason, and age) without reading raw config files, shelling out to multiple commands, or querying the database directly.

### Need

- Add one unified read-only fleet snapshot CLI command (compact human-readable text by default, plus structured JSON/JSONL output) and a matching MCP tool so orchestrator agents can inspect hosts, capacity, tiers/meters, and the live orchestration tree in a single call.
- Include in the snapshot:
  1. Configured local and remote hosts with reachability status and each host's registered capabilities showing active versus maximum concurrent slots.
  2. Configured worker tiers showing harness, model, effort, capability, and current meter/quota remaining for each tier's harness/account.
  3. Active and recent orchestrator and worker sessions and jobs linked by parent-to-child relationship, showing host, tier, model, capability, state/status, wait reason (when queued or blocked), and age.
- Add direct CLI listing subcommands for hosts and capabilities (supporting default text and JSONL output) alongside existing host probe and capability registration commands.
- Update MCP initialization/tool guidance so orchestrator agents know to inspect fleet capacity and topology when diagnosing stalls or choosing hosts/tiers.
- Keep all existing spawn, status, wait, sessions, message, and stop behaviors unchanged, and keep human-facing visual UIs out of Relajo.

### Acceptance

- Synthetic Build-host checks using temporary configs, local and stub remote hosts, registered capabilities, seeded meter readings, and parent/child sessions and jobs verify that the fleet CLI command outputs hosts, capability slot counts (used/max), tiers with meter headroom, and the parent-to-child orchestration tree including wait reasons in both readable text and structured JSON/JSONL output.
- Synthetic Build-host checks verify that an unreachable remote host is reported as unreachable in fleet output without failing or hiding local host state.
- Synthetic Build-host checks verify the MCP fleet tool returns a compact fleet summary covering hosts, capabilities, tiers/meters, and active/recent orchestration relationships, and that MCP guidance references it.
- Synthetic Build-host checks verify the CLI host list and capability list commands in both default text and JSONL output.
- Synthetic Build-host checks verify that existing spawn, status, wait, sessions, message, and stop CLI commands and MCP tools continue to behave unchanged.
