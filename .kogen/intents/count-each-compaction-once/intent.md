# Count each compaction once

Slug: count-each-compaction-once
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### Count each compaction once

### Problem
Claude Code sessions can count one compaction twice when the pre-compaction event arrives more than once.

### Need
Each compaction is counted once per session, and session stats show the real number.

### Acceptance
1. Trigger one compaction on a Claude Code session; the session shows a compaction count of 1.
2. Trigger two separate compactions; the session shows 2.
