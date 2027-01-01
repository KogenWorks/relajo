# Run tool calls concurrently and speed up job wait

Slug: concurrent-tool-calls-and-fast-job-wait
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### Run tool calls concurrently and speed up job wait

### Problem
Tool calls to the local server are handled one at a time, so a slow call blocks all other tool calls behind it. Meanwhile, waiting for a job to finish polls the local database every 250 ms and triggers lease-reaping and remote-host polling from the wait command itself.

### Need
- Handle incoming tool calls concurrently with per-call timeouts and serialized response output so one slow call does not stall unrelated calls.
- Wake up the job wait command promptly when a job finishes (using a lightweight notification or backoff) instead of polling every 250 ms.
- Keep lease reaping and remote-host polling in the background runner rather than running them inside the wait command.

### Acceptance
1. When one tool call is blocked on a slow operation, a second independent tool call still completes without waiting for the first one to finish.
2. When a tool call exceeds its timeout, it returns a timeout error rather than hanging the server.
3. Waiting on a local job returns promptly when the job completes without continuous 250 ms database polling, and the wait command does not perform background lease reaping or remote-host polling.
