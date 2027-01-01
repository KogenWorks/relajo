# Speed up fleet view on large history

Slug: fleet-indexed-session-nodes
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### Speed up fleet view on large history
### Problem
Opening the fleet view takes around half a second or more once thousands of sessions are recorded, even though it only displays a few active, named, or job-linked sessions.
### Need
Load only active, job-linked, named, and parent sessions for the default fleet view and read transcripts only for the sessions displayed, keeping --full unchanged.
### Acceptance
1. Default rel fleet and relajo_fleet load only active, job-linked, named, and parent sessions without scanning all historical rows.
2. Output matches the existing default fleet view for active, named, and job-linked sessions.
