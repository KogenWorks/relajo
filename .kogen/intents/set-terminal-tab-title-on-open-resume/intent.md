# Set terminal tab title on open/resume

Slug: set-terminal-tab-title-on-open-resume
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### Set terminal tab title on open/resume

### Problem
Opening or resuming multiple interactive orchestrators in Ghostty produces identical truncated tab titles, making it impossible to tell tabs apart.

### Need
When `rel sessions open` or `rel sessions resume` starts an interactive session on a TTY (not `--print` and not `--message`), emit a sanitized OSC 2 terminal title (`<alias-or-short-id> · <harness> (<host>)`) before launching the harness.

### Acceptance
1. Launching interactively on a TTY emits `\x1b]2;<label> · <harness> (<host>)\x07` with control characters stripped.
2. `--print` and non-TTY stdout emit no escape sequences.
