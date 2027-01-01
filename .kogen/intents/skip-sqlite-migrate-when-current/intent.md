# Skip SQLite migrate when current

Slug: skip-sqlite-migrate-when-current
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### Skip SQLite migrate when current

### Problem
Every `rel` CLI invocation re-runs dozens of schema creation statements and table-inspection queries even when the local database schema is already up to date, adding fixed latency to every command.

### Need
Record the schema version in the database and skip schema migrations when the database is already at the current version.

### Acceptance
1. Opening an already-initialized database skips schema DDL statements.
2. Opening a fresh or older database still creates and migrates all tables and indexes cleanly.
