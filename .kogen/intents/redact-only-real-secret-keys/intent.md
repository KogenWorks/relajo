# Redact only real secret keys

Slug: redact-only-real-secret-keys
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### Redact only real secret keys

### Problem
Any word ending in sk- is replaced with [REDACTED]. Task notices such as task-notification show as ta[REDACTED].

### Need
Only real secret keys are redacted. Ordinary words such as task-notification stay intact in session output.

### Acceptance
1. A task notice containing the word task-notification shows that word unchanged.
2. A real API key in the same text is still replaced with [REDACTED].
3. No file of the change, tests included, holds text that looks like a key. The tests put their sample key together from parts when they run, because Kogen refuses to commit anything that looks like a secret.
