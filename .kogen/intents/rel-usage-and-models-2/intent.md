# Send jobs to accounts that have usage left

Slug: rel-usage-and-models-2
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### Send jobs to accounts that have usage left

Slug: rel-usage-and-models-2

Depends-on: rel-session-messages-2

### Problem
rel cannot see how much of each model subscription is left or which account a person wants used first, so it keeps starting work until the provider refuses it.

### Need
The user file lists accounts: [accounts.<name>] with harness (claude, codex or agy) and, for claude and codex, home (the harness's config directory, its default one when left out). A top-level prefer = ["<name>", ...] gives the order; accounts it does not name come after, by name. agy has one account. A harness with no account listed has one account with its default home.
Readings are kept in the database, each with its time, and no model is called to get one. agy: rel serve runs agy usage --json every 5 minutes (command.data.groups, each shown as its own rows, with a name, Gemini Models or Claude and GPT models, and a buckets list holding window weekly or 5h, remaining_fraction, reset_time). codex: every 5 minutes it takes the newest rate_limits in that home's session files (primary and secondary with used_percent, window_minutes, resets_at). claude: rel starts Claude Code workers with --print --output-format stream-json --verbose, and reads the rate_limit_event in their output (unifiedWindows five_hour and seven_day with utilization and resetsAt). A window whose reset time has passed counts as full.
rel meter list shows, per account and window, the fraction left, reset time and age of the reading, or unknown.
A worker goes to the first account in prefer order of its harness with every known window at or above min_remaining (top level of the user file, default 0.2; for agy, the windows of the group the worker's model belongs to, Gemini Models for a gemini model); an unknown window does not block it. With no such account the job stays queued and rel job list says why and the earliest reset. The account is set for a claude or codex worker with CLAUDE_CONFIG_DIR or CODEX_HOME, and rel job list names it.

### Acceptance
1. rel meter list shows each listed account with fraction left, reset time and reading age taken from sample agy, codex and claude output, and unknown where none exists.
2. With the preferred account below the minimum, a job runs on the next one and rel job list names it.
3. With all below, the job stays queued and rel job list shows the earliest reset.
4. An account with no reading yet gets the job.
5. Reading usage starts no model call.
