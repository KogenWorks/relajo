# Trim relajo MCP tool schemas

Slug: adopt-relajo-mcp-schema-diet
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### Trim relajo MCP tool schemas
### Problem
`relajo` MCP tool schemas carry verbose descriptions and redundant fields that inflate prompt token usage on every turn.

### Need
`relajo` MCP tool schemas are concise while preserving every required parameter, enum, and validation rule.

### Acceptance
1. Every `relajo` MCP tool schema remains valid and accepted by MCP clients.
2. All existing `relajo` MCP tool calls and tests pass with the trimmed schemas.
