# Scope coordinator shell guard to coordinator mode

Slug: scope-coordinator-shell-guard
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### Scope coordinator shell guard to coordinator mode

### Problem
The pre-tool-use hook blocks every shell command that lacks an explicit direct-execution comment, even in normal interactive sessions. Installing the pre-tool-use hook globally therefore breaks ordinary interactive shell usage.

### Need
Limit the coordinator-only shell block to sessions that have explicitly opted into coordinator mode, so global pre-tool-use hook installation enforces destructive-command and long-sleep safety guards everywhere without blocking normal interactive shell sessions.

### Acceptance
- In a normal interactive session (not opted into coordinator mode), a safe shell command without a direct-execution comment is allowed by the pre-tool-use hook.
- In a session explicitly opted into coordinator mode, a shell command without a direct-execution comment is blocked by the pre-tool-use hook, while one with the comment is allowed.
- Destructive shell commands and long-sleep commands remain blocked by the pre-tool-use hook in both normal interactive sessions and coordinator-mode sessions.
