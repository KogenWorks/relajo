# Tighten automated context budget tests

Slug: tighten-context-budget-tests
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### Tighten automated context budget tests
### Problem
Automated context budget tests allow 16 to 24 KB for list outputs and 800 B for instructions, letting multi-kilobyte bloat slip through.
### Need
Tighten the automated budget tests to enforce 1,500 bytes for default list/status reads, 2,200 bytes for tools/list, and 450 bytes for instructions.
### Acceptance
1. Automated tests fail if default CLI/MCP list or status outputs exceed 1,500 bytes, tools/list exceeds 2,200 bytes, or instructions exceed 450 bytes.
