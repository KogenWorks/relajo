# Wait for workers and batch status cleanly

Slug: wait-and-batch-worker-status
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### Wait for workers and batch status cleanly

Slug: wait-and-batch-worker-status

### Problem

Parallel worker coordination currently forces N separate status calls per check, timer-based polling wastes coordinator turns and adds minutes of lag (up to 9m02s observed in Lab), completed job results store raw event-stream JSON truncated at 4 KB instead of the worker's clean final answer, and MCP clients receive no built-in delegation or waiting guidance.

### Need

- Extend the status tool to accept multiple job IDs or omit the ID to return active and recent jobs in one call.
- Add a job wait command supporting waiting for all or any listed jobs and an optional timeout, polling local state with negligible CPU, exiting immediately on completion with compact per-job status and clean final answers, defaulting the timeout from the caller's configured provider cache window minus 1 minute, and returning a clean partial-progress summary on timeout.
- Extract and store each worker's clean final text answer in job results instead of raw event-stream envelopes, falling back to plain output when unstructured.
- Return concise delegation and background-wait guidance in MCP initialization instructions, and update the spawn tool description to recommend background job waiting and batch status checks instead of timer polling.

### Acceptance

- Synthetic Build-host checks with stub workers verify multi-ID and omitted-ID batch status responses.
- Synthetic Build-host checks verify job waiting under wait-for-all, wait-for-any, explicit timeout, and provider-TTL default timeout, returning a clean partial-progress summary on timeout.
- Synthetic Build-host checks verify clean final-answer extraction without raw JSON event envelopes or 4 KB envelope truncation.
- Synthetic Build-host checks verify MCP initialization instructions and updated spawn tool guidance.
