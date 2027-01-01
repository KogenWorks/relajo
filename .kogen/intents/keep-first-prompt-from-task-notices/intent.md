# Keep task notices out of first prompt

Slug: keep-first-prompt-from-task-notices
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### Keep task notices out of first prompt

### Problem
Harness task notices replace a session's first prompt, so the session list shows a notice instead of the real opening request.

### Need
A session's first prompt stays the first real request from the user, even after task notices arrive.

### Acceptance
1. Open a session with a real request, then let a task notice arrive; the session list still shows the real request as the first prompt.
2. A session whose first message is a task notice shows the next real user message, or nothing if none exists.
