# Emit strict camelCase hook config and responses

Slug: emit-strict-hook-schema
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### Emit strict camelCase hook config and responses

### Problem
Global hook installation for strict camelCase protojson hook hosts writes nested matcher-style hook entries instead of top-level named-hook flat arrays, and hook responses include fields that strict per-event schemas reject (`decision` on pre-invocation events, and `injectSteps` on stop events).

### Need
Global hook installation for strict camelCase protojson hook hosts emits valid top-level named-hook flat-array configuration for `PreInvocation` and `Stop`. Hook responses for those events emit only the fields valid for each event:
- `PreInvocation` returns only `injectSteps` and `terminationBehavior`, with no `decision` field.
- `Stop` returns only `decision` and `reason`, placing any pending messages in `reason` and omitting `injectSteps`.

Existing hook configurations and responses for other hook hosts stay unchanged.

### Acceptance
1. Running global hook installation for a strict camelCase protojson hook host writes a configuration file with top-level `PreInvocation` and `Stop` flat-array entries rather than nested matcher objects.
2. Invoking the hook handler with a `PreInvocation` event returns JSON containing only `injectSteps` and `terminationBehavior` (no `decision` key).
3. Invoking the hook handler with a `Stop` event when pending messages exist returns JSON containing only `decision` and `reason` with the pending messages in `reason` (no `injectSteps` key).
4. Invoking the hook handler for other supported hook hosts continues to return their existing response format unchanged.
