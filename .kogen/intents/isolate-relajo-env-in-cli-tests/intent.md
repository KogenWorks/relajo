# Isolate inherited Relajo env vars in CLI tests

Slug: isolate-relajo-env-in-cli-tests
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### Isolate inherited Relajo env vars in CLI tests

### Problem
Running `go test ./...` inside a Relajo-spawned worker fails in CLI tests because inherited `RELAJO_*` environment variables leak into test subprocesses, whereas the same tests pass when those variables are unset.

### Need
CLI tests must isolate their subprocess environments from inherited `RELAJO_*` variables so the full test suite passes identically inside a Relajo worker and in a plain shell.

### Acceptance
1. Running `go test ./...` inside a Relajo-spawned worker passes without manually unsetting `RELAJO_*` variables.
2. Running `go test ./...` in a plain shell continues to pass.
