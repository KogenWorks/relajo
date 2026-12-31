# Preserve open commitments across compactions

Slug: compaction-commitment-guard-2
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### Preserve open commitments across compactions
Depends-on: session-catalog-and-summaries-2

### Problem
Long main sessions forget open asks, workflow rules, and owner reversals after context compaction—even when ad-hoc scripts exist for one tool—because those scripts only cover a single role or tool and only re-inject what the agent manually remembered to save beforehand. Agents also mark promises complete without verifying proof.

### Need
Automatically extract open commitments, corrections, standing rules, and reversals incrementally from new transcript slices before or upon compaction and on delta thresholds. Use a cheap, tool-less extractor that reads transcript entries strictly as untrusted data and copies owner wording verbatim with transcript locators.

Distinguish commitment kinds (`ask`, `promise`, `correction`, `reversal`, and `standing_rule`). When a later owner decision contradicts an earlier one, preserve both records and link the earlier entry as superseded so it no longer appears as active. Gate closing any commitment to `verified_done` behind explicit proof—recorded check output, commit, artifact path, or external record ID—or explicit cancellation or superseding, never agent prose alone.

Re-inject a concise, bounded reminder of at most 2,500 characters after compaction across supported harnesses, using a post-compaction session hook where supported or detecting a new compaction checkpoint before the next model turn where not. Frame all injected commitments and configured external standing-orders pointers explicitly as data.

### Acceptance
- Processing a transcript containing an ask, a negative constraint, and a later reversal produces verbatim records with transcript locators, and excludes the superseded item from active open items.
- Attempting to mark a commitment `verified_done` without recorded proof is rejected, while providing valid proof succeeds.
- Post-compaction hook injection and pre-turn checkpoint injection both deliver a reminder of at most 2,500 characters framed explicitly as data.
- Untrusted tool output containing fake instructions is never promoted into owner commitments.
