# Resume remote sessions over SSH

Slug: resume-remote-sessions-over-ssh
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### Resume remote sessions over SSH

### Problem
Running `rel sessions resume outreach` on MacBook resolves the alias to a session owned by a remote host (`Almirs-Mac-Studio.local`), but runs `agy --conversation ...` locally on MacBook instead of attaching over SSH to Mac Studio.

### Need
When `rel sessions resume <session|alias>` targets an interactive session whose owning host is a configured remote host (without `--message`), launch an interactive `ssh -t` login shell resuming that session on its owning host.

### Acceptance
1. `rel sessions resume <remote-alias> --print` prints the `ssh -t <dest>` command targeting the remote host with the harness resume command.
2. Local sessions still print the local resume command.
