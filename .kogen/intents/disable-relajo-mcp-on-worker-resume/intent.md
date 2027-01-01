# Disable Relajo MCP when resuming leaf workers

Slug: disable-relajo-mcp-on-worker-resume
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### Disable Relajo MCP when resuming leaf workers
### Problem
New leaf workers disable the Relajo MCP server, but resuming a leaf worker session via an incoming message does not apply the same MCP-disable flags.
### Need
Apply the same MCP-disable configuration when resuming a leaf worker headlessly as when starting a new leaf worker.
### Acceptance
1. Headless resume of a leaf worker disables the Relajo MCP server unless explicitly opted in.
2. Interactive orchestrator resumes keep Relajo MCP enabled.
