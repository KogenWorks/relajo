# Reuse SSH ControlMaster connections

Slug: reuse-ssh-controlmaster-mux
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### Reuse SSH ControlMaster connections

### Problem
Each remote SSH call pays ~281ms cold handshake overhead instead of ~42.5ms with connection multiplexing.

### Need
Reuse SSH `ControlMaster` multiplexed connections for remote host operations.

### Acceptance
1. Repeated remote host operations reuse an existing SSH control socket when available.
