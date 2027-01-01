# Add KV+Ref replies and spill bulky messages

Slug: kv-ref-worker-and-peer-comms
Model: not applicable — no new state; only the injected text and the instructions change
Acceptance:
- .kogen/intents/kv-ref-worker-and-peer-comms/acceptance.feature
- features/steps/kv-ref-worker-and-peer-comms__steps.js

The Relajo MCP instructions guide callers and spawned workers to return flat `key: value` summaries (`status`, `summary`, `artifact: /path`, `unknown`) with file pointers for bulky outputs. A bulky `relajo_message` body, above about 1.5 KB, is written to a file, and the receiver gets a compact preview and the file path in place of the body.

Build changes the instructions in `runner/mcp.go`, the text injected for a message both by the hooks and by a wake, their Go tests, and the Workers section of `README.md` (the reply shape and the message spill).

## Decisions
- A bulky message is spilled when it is injected into the receiver (hook delivery and wake payload), on the receiving machine; the stored body stays whole, so `rel message list` and `rel message inbox` are unchanged. (decision: D1, round 1) (evidence: runner/handoffs.go; runner/hooks.go; runner/store.go) (source: request)
- A relajo_message body above about 1.5 KB is bulky and is injected as a preview and a file path; a shorter body is injected whole. (decision: D7, round 1) (evidence: runner/handoffs.go) (revises: D2 because it fixed an exact limit and a scope that the request does not state) (source: request)
- The spill file holds the whole body, and the injected text is a compact preview with the path of that file. (decision: D8, round 1) (evidence: runner/handoffs.go) (revises: D3 because it fixed a location, file name and preview length that the request does not require) (source: request)
- If the spill file cannot be written, the delivery returns the error and the message stays undelivered; the full body is not injected instead. (decision: D4, round 1) (evidence: runner/store.go) (source: request)
- The reply contract is guidance in the MCP instructions only. Spawned leaf workers do not load the MCP server by default, so the instructions tell callers to ask for the shape in each task and tell a worker that reads them to answer that way; no task text is rewritten and no worker's MCP setup changes. (decision: D5, round 1) (evidence: README.md; runner/mcp.go) (assumption: guidance through the caller's task is enough for workers started without MCP) (source: request)
- The instructions stay within the existing 800 byte budget. (decision: D6, round 1) (evidence: runner/budget_test.go) (source: request)

## Source comparison
- Guide callers and spawned workers via MCP instructions: addressed (D5, D6; first scenario).
- Flat key: value summaries with status, summary, artifact: /path, unknown, and file pointers for bulky outputs: addressed in the instructions (first scenario).
- Spill bulky relajo_message bodies above ~1.5 KB to a file and inject a compact preview and file path into the receiver: addressed (D1, D7, D8, D4; second and third scenarios).

## Tests
- The MCP instructions ask for the reply shape within their byte budget: TestMCPInstructionsAndToolSchemasStayWithinByteBudgets in runner/budget_test.go (existing)
- A body below the spill limit is injected whole and one above it is spilled: a new table test at the chosen limit in runner/messages_test.go (unit)
- A hook delivery of a bulky message writes the whole body to a file, injects preview and path, and keeps the stored body: a new test in runner/messages_test.go (integration)
- A waking bulky message sends preview and path to the resumed session: a new test in runner/messages_test.go (integration)
- A spill write failure leaves the message undelivered: a new test in runner/messages_test.go (integration)

## Feasibility
- none
