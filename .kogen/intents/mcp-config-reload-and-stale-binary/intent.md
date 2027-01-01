# Reload MCP config and warn on stale binary

Slug: mcp-config-reload-and-stale-binary
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### Reload MCP config and warn on stale binary

### Problem
A running `rel mcp` server loads its configuration once at startup and never checks for edits, so adding a tier, host, or permission setting has no effect until the session restarts. Similarly, when `rel` is upgraded on disk, long-lived MCP sessions keep running the old binary with no warning.

### Need
Reload the configuration automatically when its modification time changes, and surface a clear one-line warning in MCP tool output when the `rel` binary on disk is newer than the running server process.

### Acceptance
- Editing the configuration file while `rel mcp` is running takes effect on the next `relajo_spawn` call without restarting the MCP server.
- Replacing the `rel` executable on disk while `rel mcp` is running causes subsequent MCP tool responses to include a one-line notice that the binary was updated and a restart is needed.
- When neither the configuration file nor the binary has changed, tool behavior and output remain unchanged.
