# Record the parent session on jobs

Slug: record-parent-session-on-jobs
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### Record the parent session on jobs

### Problem
Jobs do not record which session started them unless the parent is passed by hand. Jobs started from Antigravity through the MCP tool are never linked.

### Need
Every job records the session that started it, including jobs started through the MCP tool.

### Acceptance
1. Start a job from a session without passing any parent option; the job shows that session as its parent.
2. Start a job through the MCP spawn tool from an Antigravity session; the job shows that session as its parent.
