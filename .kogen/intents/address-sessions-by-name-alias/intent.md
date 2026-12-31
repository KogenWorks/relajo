# Address sessions across hosts by named alias

Slug: address-sessions-by-name-alias
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### Address sessions across hosts by named alias

Slug: address-sessions-by-name-alias

### Problem

Addressing another long-lived orchestrator session across hosts requires copying its raw UUID; full-text search is fuzzy and can match the wrong session or miss sessions without extracted prompts.

### Need

- Allow assigning short mutable names (aliases such as `outreach`, `distribution`, `factory-manager`) to sessions at start time or retroactively via CLI and MCP, with reassigning a name cleanly moving it to the new session UUID (and allowing unsetting/clearing an alias).
- Sync session aliases across hosts as part of existing session catalog export/import/sync so any host resolves an alias to its current session UUID and owning host automatically.
- Resolve either an alias or a raw UUID wherever a session identifier is accepted (status inspection, messaging, session details, and fleet inspection), and show named sessions clearly in fleet output.
- Keep all existing UUID-based commands, MCP tools, and catalog sync behavior unchanged.

### Acceptance

- Synthetic Build-host check assigns a name alias at session start and retroactively to an existing session, verifies reassigning moves the alias to the new session UUID, and verifies status inspection, messaging, session show, and fleet output resolve and display the alias cleanly.
- Synthetic Build-host check exports and imports a catalog containing named sessions across two databases/hosts and verifies the remote host resolves the alias to the owning session UUID and host.
- Synthetic Build-host check verifies unknown aliases return a clear error and existing UUID-based calls behave unchanged.
