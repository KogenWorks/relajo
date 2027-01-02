# Count Antigravity checkpoint compactions

Slug: count-antigravity-checkpoint-compactions
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### Count Antigravity checkpoint compactions

### Problem
Antigravity sessions miss compactions recorded as checkpoints, and their turn counts are inflated, so session stats are wrong.

### Need
Checkpoint compactions in Antigravity sessions are counted, and each turn is counted once.

### Acceptance
1. An Antigravity session with one checkpoint compaction shows a compaction count of 1.
2. An Antigravity session with N user messages shows a turn count of N.
