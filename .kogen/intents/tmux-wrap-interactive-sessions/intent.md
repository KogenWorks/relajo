# Keep interactive sessions alive across drops

Slug: tmux-wrap-interactive-sessions
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### Keep interactive sessions alive across drops
### Problem
Interactive sessions opened or resumed with rel sessions open and rel sessions resume (especially over SSH to a remote host) die whenever SSH drops or a terminal tab closes, forcing users to reopen sessions manually with raw SSH commands.
### Need
When tmux is installed on the target host, wrap interactive sessions in a named persistent tmux session and reattach cleanly on resume.
### Acceptance
1. When tmux is available on the target host, rel sessions open starts the interactive session inside a named tmux session.
2. rel sessions resume reattaches to the existing tmux session cleanly across SSH drops.
