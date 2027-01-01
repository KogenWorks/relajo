# Allow relajo_wait to exceed default MCP timeout

Slug: mcp-wait-timeout-override
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### Allow relajo_wait to exceed default MCP timeout

### Problem
The MCP server enforces a uniform 30-second tool-call timeout across all tools. A blocking `relajo_wait` call configured to wait 45–55 seconds for a worker job to finish is killed at 30 seconds before the job completes, forcing agents back into multi-turn polling loops.

### Need
Exempt `relajo_wait` from the 30-second default MCP tool timeout so it can wait up to its requested duration (for example, 45–55 seconds) and return the completed job result in a single call.

### Acceptance
- Calling `relajo_wait` with a 45-second wait on a job that finishes after 35 seconds returns the completed job result without a 30-second timeout error.
- Calling `relajo_wait` with a 45-second wait on a job that is still running after 45 seconds returns a clean timeout/still-running status after the requested wait rather than failing at 30 seconds.
- Other MCP tools continue to enforce the default 30-second timeout.
