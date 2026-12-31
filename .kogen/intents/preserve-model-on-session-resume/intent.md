# Preserve stored model when resuming a session

Slug: preserve-model-on-session-resume
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### Preserve stored model when resuming a session

### Problem
Resuming a recorded session omits its stored model and provides no way to override the model or effort level. As a result, headless session resume fails on model-selection rules.

### Need
Resuming a recorded session preserves its stored model by default and accepts explicit model and effort overrides, so headless resume succeeds without failing on model-selection rules.

### Acceptance
1. Resuming a recorded session without override flags uses the model stored in that session's record.
2. Resuming a recorded session with an explicit model override uses the requested model instead of the stored model.
3. Resuming a recorded session with an explicit effort override applies the requested effort level.
4. Headless resume of a recorded session completes without failing on model-selection rules.
