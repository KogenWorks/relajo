# Track local token savings and guard events

Slug: guardrails-and-usage-stats-2
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### Track local token savings and guard events
Depends-on: compaction-commitment-guard-2

### Problem
Users have no local way to see whether delegation and hooks actually reduce token spend, what destructive or wasteful actions guardrails blocked—such as unauthorized force-pushes, making a private repository public, or worker sleep and poll loops—or how often sessions compacted and wedged, without relying on third-party telemetry.

### Need
Record per-job and per-session token and cost figures locally—including input, output, cache read, cache write, reasoning, and cost—when reported by the harness, leaving fields unset or unknown when not reported. Maintain a compact, purgable local operational event log with configurable retention defaulting to 30 days for discrete events such as guardrail denials, compactions, stuck detections, meter waits, host headroom refusals, wake decisions, and runaway-output spools.

Enforce safe-by-default pre-tool guardrails across harnesses: block destructive repository history or visibility actions—force-push, history-rewriting push, repository deletion, and changing visibility to public—unless backed by an explicit owner override record, and block long sleep or polling loops inside delegated workers, logging every denial.

Provide `rel stats` with human-readable text output by default and `--jsonl` for scripts, reporting local token and cache totals by tier, harness, and namespace, compaction counts, and guardrail block counts over a requested window, plus an event prune action honoring retention.

### Acceptance
- Token totals are populated accurately where reported by a harness and remain cleanly unset where missing.
- Pre-tool guardrails deny destructive repository commands and long worker sleep or polling loops while logging guard events, and allow an exact matching command when a valid owner override record is present.
- `rel stats` outputs human-readable text by default and valid `--jsonl` when requested, and retention pruning removes expired events while preserving newer events and session summaries.
