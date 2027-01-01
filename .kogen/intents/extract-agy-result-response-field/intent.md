# Extract result.response in stream-json

Slug: extract-agy-result-response-field
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### Extract result.response in stream-json

### Problem
`rel job wait` on a finished `agy` job still displays truncated `{"event":"init","tools":[...]}` JSON instead of the final answer because `agy`'s final result event stores the answer in a nested `result.response` field.

### Need
Extract the final answer text from `result.response` (as well as `text` and `content`) in stream-json output so `rel job wait` and `relajo_status` display the actual answer.

### Acceptance
1. A stream-json job ending with `{"event":"result","result":{"response":"CLEAN_OK\n"}}` displays `CLEAN_OK` in `rel job wait` without the `init` tools preamble.
