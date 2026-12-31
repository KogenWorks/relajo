# Fix headless start, retry, resume, and review

Slug: fix-headless-agent-execution
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### Fix headless start, retry, resume, and review

### Problem
Headless agent execution fails across several supported harnesses and lifecycle commands:
- Starting a headless run fails on one harness because the prompt is placed after other flags, causing an option flag to be parsed as the prompt, and fails on another harness outside trusted repositories or when using a deprecated effort flag.
- Resuming a session non-interactively hangs on an interactive trust prompt.
- Retrying a failed session fails because the required model selection is omitted or a rollout filename is passed instead of the real session ID.
- Running a blind review fails because no model or effort is passed, and same-family refusal is inconsistent across harnesses.

### Need
Headless start, non-interactive resume, session retry, and blind review should succeed reliably across all supported harnesses with valid flags, real session IDs, explicit model/effort selection, and consistent same-family refusal.

### Acceptance
- Starting a headless session succeeds in both trusted and untrusted working directories across all supported harnesses, passing the prompt and current effort flag in the expected order.
- Resuming a session non-interactively completes without hanging on a workspace trust prompt.
- Retrying a failed session passes the real session ID (not a rollout filename) and an explicit model/effort selection, and succeeds across supported harnesses.
- Running a blind review passes explicit model/effort selection and succeeds cross-family across all supported harnesses.
- Requesting a blind review with a reviewer harness from the same model family as the worker is consistently refused across all supported harnesses.
