# Select multi-seat accounts by earliest reset

Slug: select-accounts-by-earliest-reset
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### Select multi-seat accounts by earliest reset

Slug: select-accounts-by-earliest-reset

### Problem

When a user configures multiple accounts for the same harness with staggered weekly reset times, worker dispatch always picks in static preference order and ignores which account's weekly quota expires sooner. In addition, a flat minimum-remaining floor blocks spending the remaining weekly quota (e.g., 16% left) even hours before that account's weekly reset, stranding expiring quota while burning a freshly reset account.

### Need

- Among eligible configured accounts for a harness (with short-window headroom above the configured floor and remaining weekly quota), automatically select the account whose upcoming weekly (or longest-window) reset timestamp is earliest, using the configured preference list only to break ties or when reset timestamps are unavailable.
- When an account's weekly (or longest) window resets soon (within 24 hours), allow spending its remaining weekly quota down to a minimal safety floor (e.g., 2%) while still honoring short-window (e.g., 5-hour) floors so expiring weekly quota is drained rather than stranded.
- Surface the selected account and reason in meter/fleet inspection output and dispatch logs, while keeping single-account behavior and all existing commands unchanged.

### Acceptance

- Synthetic Build-host check with two configured accounts for the same harness and seeded readings verifies that an account resetting in 8 hours with 16% weekly / 85% short-window remaining is selected over an account resetting in 6 days with 100% weekly / 99% short-window remaining, even when the 6-day account is listed first in preference order and the default minimum-remaining floor is 20%.
- Synthetic Build-host check verifies that when the soonest-resetting account's short window drops below the floor (or its weekly remaining hits the minimal expiring floor), selection fails over cleanly to the second account.
- Synthetic Build-host check verifies that when the second account's weekly reset becomes earlier than the first, selection automatically switches to the second account without config changes, and when reset timestamps tie or are missing, configured preference order is preserved.
- Synthetic Build-host check verifies that the selected account and selection reason (e.g., earliest weekly reset, tie-break by preference order, or fallback on missing reset timestamp) are surfaced in meter/fleet inspection output and dispatch logs.
- Synthetic Build-host check verifies single-account configs and existing dispatch/meter commands behave unchanged.
