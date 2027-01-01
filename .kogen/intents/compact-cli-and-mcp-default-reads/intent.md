# Trim redundant defaults in CLI and MCP reads

Slug: compact-cli-and-mcp-default-reads
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### Trim redundant defaults in CLI and MCP reads
### Problem
Default list, fleet, and status reads cost 2.5 to 4.6 KB per call because every row repeats default values, full paths, and long raw previews.
### Need
Omit default/empty fields, shorten home paths, trim inline previews, and tighten MCP instructions and schemas so default CLI and MCP reads stay within 1,500 bytes.
### Acceptance
1. Default rel fleet, rel job list, rel sessions list, rel sessions find, relajo_fleet, relajo_sessions, and relajo_status stay at or below 1,500 bytes.
2. mcp tools/list stays at or below 2,200 bytes and initialize.instructions at or below 450 bytes.
