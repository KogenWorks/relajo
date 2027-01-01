# Compact MCP tool schemas

Slug: compact-mcp-tool-schemas
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### Compact MCP tool schemas

### Problem
`rel mcp` `tools/list` emits 6,308 B (~1,577 tokens) on every orchestrator turn, repeating tier lists and boilerplate parameter descriptions.

### Need
Tighten all 8 tool and 24 parameter descriptions to concise 1-line specs (`<= 2,800 B` total) while keeping required semantics and examples.

### Acceptance
1. `tools/list` on `rel mcp` is at most 2,800 bytes.
2. All 8 tools retain their names, required parameters, and 1-line usage hints.
