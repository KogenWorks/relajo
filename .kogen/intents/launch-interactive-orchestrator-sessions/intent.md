# Launch interactive orchestrator sessions cleanly

Slug: launch-interactive-orchestrator-sessions
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### Launch interactive orchestrator sessions cleanly

Slug: launch-interactive-orchestrator-sessions
Depends-on: wait-and-batch-worker-status

### Problem

Users have no clean way to launch an interactive session in explicit orchestrator mode versus direct mode, and coordinators in harnesses with built-in subagent tools bypass Relajo's meter- and host-aware dispatch by invoking native subagent tools directly.

### Need

- Add an interactive session start command for a chosen harness with explicit orchestrator or direct mode (and a print-preview option) to launch an interactive terminal session with an explicit role, while keeping plain harness launches untouched for direct work.
- In orchestrator mode, pass native subagent-disabling CLI flags for harnesses that support them, and have the pre-tool hook deny native subagent tool calls with a message pointing to Relajo's spawn tool.
- In direct mode, keep direct edits, shell commands, and native tools unblocked while still tracking sessions, usage, and messages.

### Acceptance

- Synthetic Build-host checks verify orchestrator versus direct launch command and environment using print preview and a stub harness binary.
- Synthetic Build-host checks verify pre-tool hook deny versus allow decisions for synthetic native subagent payloads by role.
- Synthetic Build-host checks verify existing session start behavior remains unchanged.
