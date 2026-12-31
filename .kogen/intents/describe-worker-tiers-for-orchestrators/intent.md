# Advertise worker tier descriptions to agents

Slug: describe-worker-tiers-for-orchestrators
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### Advertise worker tier descriptions to agents

Slug: describe-worker-tiers-for-orchestrators

### Problem

Personal worker tier definitions expose only tier names in the spawn tool schema and fleet output, leaving orchestrators guessing which tier to pick for each kind of job (for example, keeping prose/writing off certain models while using them for code or audits).

### Need

- Support an optional short `description` field on each configured worker tier in user configuration.
- Surface each tier's description inline in the MCP spawn tool description and in fleet inspection output (text and structured JSON/JSONL) so orchestrators on any harness see when to pick each tier automatically.
- Keep tiers without a description valid and unchanged across all existing spawn, status, fleet, and configuration loading paths.

### Acceptance

- Synthetic Build-host check with a temporary config defining tiers with and without descriptions verifies that MCP tool listing includes each configured tier's description inline in the spawn tool description, and fleet CLI/MCP output displays the descriptions in both text and JSONL formats.
- Synthetic Build-host check verifies existing configs without tier descriptions load and dispatch workers unchanged.
