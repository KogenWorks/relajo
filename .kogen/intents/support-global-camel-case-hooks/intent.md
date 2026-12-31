# Support global camelCase hook format

Slug: support-global-camel-case-hooks
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### Support global camelCase hook format

### Problem
Hook installation only targets project-local settings, and the hook runner only reads and emits snake-case hook payloads. Agent harnesses that configure hooks globally at the machine level and exchange camelCase payloads (such as camelCase conversation IDs, hook event names, tool call objects, step injection arrays, and decision fields under flat pre-invocation and stop arrays) cannot receive peer messages, compaction reminders, or stop summaries.

### Need
Support installing machine-level global hooks alongside project-local hooks, and support reading and emitting the camelCase hook format so harnesses using that schema receive peer messages, compaction reminders, and stop summaries natively.

### Acceptance
- Running the hook installer with a global option writes the hook configuration to the machine-level user configuration without modifying any project-local directory.
- Invoking the pre-invocation hook with a camelCase payload containing a conversation identifier, hook event name, and tool call object returns a valid camelCase response with a decision field and injected step messages when peer messages or compaction reminders are pending.
- Invoking the stop hook with a camelCase payload returns a valid camelCase response containing the stop summary and any pending injected steps.
- Existing project-local hook installation and snake-case hook payloads continue to work unchanged.
