# Extract final answer from stream-json

Slug: extract-final-answer-from-stream-json
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### Extract final answer from stream-json

### Problem
When an agy worker finishes, `rel job wait` and `relajo_status` return truncated raw `stream-json` starting with `{"event":"init","tools":[...]}` (~2 KB of tool names), hiding the actual final answer and forcing an extra file read plus ~500 wasted tokens per completed job.

### Need
Extract the worker's final answer text for `rel job wait` and `relajo_status` instead of raw `init` JSON lines, keeping the full raw stream only on disk.

### Acceptance
1. Running a headless job that returns `OK1` shows `OK1` cleanly in `rel job wait` output without the `{"event":"init","tools":[...]}` preamble.
2. The full raw stream remains accessible on disk at `result_path`.
