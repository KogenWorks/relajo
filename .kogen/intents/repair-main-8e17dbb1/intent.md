# Repair the runner race test timeout

Slug: repair-main-8e17dbb1
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### Repair the runner race test timeout

### Problem

Commit `8e17dbb10870` on `main` failed the declared check `CGO_ENABLED=1 go test -race ./...` on a Linux machine: the tests of `runner` reached Go's limit of ten minutes (`FAIL github.com/KogenWorks/relajo/runner 600.130s`). No single test hangs. The tests create hundreds of databases, and `applySchema` in `runner/store.go` commits each statement of the schema on its own, so every new database costs about 50 disk flushes.

On a Mac with durable flushes switched on, opening one new database took 434 ms, and 160 ms when the schema was made in one transaction. The `runner` tests then passed in 73 seconds, where before they had passed a limit of 125 seconds.

### Need

- A database's schema is created or upgraded in one write transaction. The resulting schema, its version number and the upgrade of older databases stay as they are.
- Checks, their time limit and existing tests stay; no test is skipped or removed.

### Acceptance

1. Creating a new database commits its schema once; a test proves it.
2. An older database is still upgraded, and a current one is left alone.
3. Every declared check passes on `main`.
