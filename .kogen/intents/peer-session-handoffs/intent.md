# Route peer handoffs by session UUID

Slug: peer-session-handoffs
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### Route peer handoffs by session UUID
Depends-on: guardrails-and-usage-stats-2

### Problem
When coordinating multiple long-lived interactive sessions across machines, the human becomes a manual message proxy—copying context, file paths, and completion notices between sessions and waiting to forward status updates once one agent finishes before another can proceed. Agents also should not need to know or track which host another session runs on.

### Need
Provide location-transparent peer messaging and tracked handoffs addressed strictly by session UUID (`rel message send <uuid> <text>`). Sending agents never specify a host or transport: Relajo resolves the target UUID through the synced session catalog, delivers locally when the session is on the same machine, and forwards the message plus any `--attach <file>` attachments over the configured host transport when the session lives on another machine. When a session restarts as a fresh continuation after cache expiry or compaction, messages addressed to the original UUID automatically follow its recorded continuation lineage to the active session.

Stamp every outgoing peer message with a unique message identifier so repeated or similar status updates are never silently dropped by harness peer-deduplication rules.

When `--wake` is requested for an existing live interactive session, choose the safe wake transport for that session's harness and permission mode so the open terminal session is never wedged: use the harness's native non-sidecar live message send where supported; use live peer socket delivery only for standard or auto interactive sessions; for bypass-permissions interactive sessions where live peer sockets trigger a blocking confirmation modal, fall back to hook-inbox delivery or headless resume without sending a peer-socket prompt; and for harnesses without a live socket, deliver via hook inbox, daemon, or resume.

Support tracked baton handoffs (`--then-notify <uuid>` on `rel message send`, plus `rel handoff done <id> [--proof <text>]` and `rel handoff list`): when session A sends a tracked request to session B with `--then-notify <uuid-C>`, marking that handoff done with recorded proof automatically forwards a compact verified completion envelope (with pointers and proof) to session C's UUID wherever it runs and wakes it, without human relay. Support an explicit owner-gate marker (`--needs-owner`) so routine peer facts, artifacts, and dependency unblocks flow automatically while true owner approvals surface cleanly to the human inbox (`rel inbox --owner`).

### Acceptance
- Sending `rel message send <uuid> "Status: ready" --attach sample.txt` succeeds identically whether `<uuid>` is local or registered on a second configured host (verified on the build host via a synthetic remote transport), transferring the attachment transparently without the caller naming a host.
- Sending two identical consecutive messages to a live peer session assigns distinct message IDs so both are delivered rather than deduplicated.
- Sending a message to a superseded UUID whose catalog record links to a fresh continuation delivers the message to the active continuation session.
- Waking a live interactive session uses the safe harness transport: native live send without sidecar-only flags where supported, live peer channel on standard or auto sessions, and hook or resume fallback—never the modal-triggering peer socket—on bypass-permissions sessions (verified via synthetic harness adapters on the build host).
- Sending a tracked handoff from session A to session B with `--then-notify <uuid-C>` and completing it with `rel handoff done <handoff-id> --proof "sha256:abc"` automatically enqueues and delivers the verified completion envelope to session C's UUID, while an approval-gated message marked `--needs-owner` appears in `rel inbox --owner` without auto-approving.
