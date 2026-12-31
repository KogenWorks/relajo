# Poll proactive meters for all configured accounts

Slug: poll-meters-for-all-configured-accounts
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### Poll proactive meters for all configured accounts

Slug: poll-meters-for-all-configured-accounts
Depends-on: select-accounts-by-earliest-reset

### Problem

Usage polling proactively refreshes quota readings for some harnesses, but for harnesses that only emit rate-limit events reactively during a failed/throttled run, configured multi-seat accounts have no proactive remaining-percentage or reset-timestamp readings before dispatch — leaving earliest-reset account selection and meter/fleet inspection blind until a job hits a limit.

### Need

- Proactively refresh short-window and weekly usage readings (remaining fraction and reset timestamp) for every configured account across all supported harnesses during daemon usage polling and on-demand meter inspection.
- Support reading per-account usage either directly from each account's configured home/credentials directory or via an optional per-account configured meter command/source (for setups where seat tokens or seat meter logs live outside the default config directory).
- Store normalized per-account readings in the local database, degrading gracefully per account when one account's credentials or meter source is missing or unreachable without breaking other accounts or blocking dispatch.
- Keep existing harness meter polling, fleet/meter output compatibility, and job dispatch unchanged.

### Acceptance

- Synthetic Build-host check with two configured accounts for a harness (one using a stub home/credentials source and one using an optional per-account meter command returning short-window and weekly remaining fractions and reset timestamps) verifies that daemon usage polling and on-demand meter inspection populate normalized readings for both accounts and feed them into earliest-reset account selection.
- Synthetic Build-host check verifies that when one account's meter source fails or is absent, the healthy account's readings are still recorded and selectable without crashing polling.
- Synthetic Build-host check verifies existing meter polling and list output for already-supported harnesses remain unchanged.
