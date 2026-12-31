# Fail when messaging an unconfigured remote host

Slug: fail-on-unconfigured-remote-host
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### Fail when messaging an unconfigured remote host

### Problem
Sending a peer message to a session recorded on a host that is neither the local host nor any configured remote host exits with status zero and silently queues the message locally.

### Need
Sending a peer message to a session recorded on an unconfigured remote host returns a clear non-zero error instead of silently queueing the message locally.

### Acceptance
1. Sending a peer message to a session recorded on a host that is neither the local host nor any configured remote host exits with a non-zero status.
2. The command prints a clear error message indicating that the target host is not configured.
3. No local message queue entry is created when the target host is unconfigured.
4. Sending a peer message to a session on the local host or a configured remote host continues to succeed as before.
