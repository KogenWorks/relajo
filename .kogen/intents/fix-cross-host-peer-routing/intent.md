# Route cross-host peer messages by host alias

Slug: fix-cross-host-peer-routing
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### Route cross-host peer messages by host alias

### Problem
Cross-host peer messaging and remote job dispatch fail to reach remote hosts:
- Sending a message with an attachment and wake flag to a remote session UUID queues locally instead of resolving the configured host alias against remote hostnames and delivering the message and attachment.
- Queuing a job that requires a remote host capability resolves to the remote host alias, but the local runner leaves it queued instead of dispatching it to the remote host.

### Need
Cross-host peer messages, attachments, live wakes, and remote-capability jobs should route to the configured remote host alias and execute there rather than stalling locally.

### Acceptance
- Sending a message with an attachment and wake flag to a remote session UUID resolves the configured host alias, transfers the attachment, delivers the message to the remote inbox, and wakes the remote session.
- Queuing a job with a capability owned by a configured remote host dispatches and runs the job on that remote host instead of leaving it queued locally.
- Local peer messaging and local job execution continue to work unchanged when no remote host is targeted.
