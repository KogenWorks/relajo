# Auto-detect session origin and role

Slug: auto-detect-session-origin-and-role
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### Auto-detect session origin and role

### Problem

Interactive sessions started by a human cannot be distinguished automatically from headless or subagent sessions started by another agent or script across supported harnesses. Without automatic origin detection, role assignment relies on manual session-tracking files. In addition, the coordinator's shell guard needs to permit the tool's own commands and routine read, inspect, build, and test commands while blocking destructive repository commands, long sleeps, and raw agent launches.

### Need

Automatically classify human-started interactive sessions as coordinators by default and agent-started or script-started headless and subagent sessions as workers using each harness's native origin signals (such as local session history or metadata, subagent flags, headless flags, and interactive terminal or role environment), without requiring manual session-ID files. Allow the coordinator's pre-tool-use guard to pass the tool's own commands and routine shell checks while hard-blocking destructive repository actions, long worker sleeps, and direct agent launches.

### Acceptance

- Starting an interactive session as a human classifies the session as a coordinator by default without creating or reading a manual session-ID file.
- Starting a headless or subagent session from an agent or script classifies the session as a worker using the harness's native origin signals.
- Running the tool's own commands or routine read, inspect, build, and test commands in a coordinator session is allowed by the shell guard.
- Attempting a destructive repository command, a long sleep, or a raw agent launch in a coordinator session is hard-blocked by the shell guard with a clear reason.
