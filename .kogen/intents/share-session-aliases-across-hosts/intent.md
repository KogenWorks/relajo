# Share session aliases across configured hosts

Slug: share-session-aliases-across-hosts
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### Share session aliases across configured hosts

### Problem
Session aliases are stored only in each machine's local database. An alias created on one machine (such as the 4 aliases on the primary workstation) is unknown on a configured remote host (which has 0 aliases), so targeting or messaging a session by alias fails when run from another host.

### Need
- Propagate or resolve session aliases across configured hosts so an alias defined on one host can be used to look up and message that session from any other configured host.

### Acceptance
1. Creating a session alias on one configured host makes that alias resolvable when listing or messaging sessions from another configured host.
2. Updating or removing a session alias on one host is reflected when resolving that alias from another configured host.
3. Existing local alias resolution continues to work when no remote hosts are configured.
