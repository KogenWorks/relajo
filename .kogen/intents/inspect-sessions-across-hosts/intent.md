# Inspect live sessions across hosts cleanly

Slug: inspect-sessions-across-hosts
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### Inspect live sessions across hosts cleanly

### Problem

Inspecting a session by UUID from another machine returns stale cached local state or fails with a missing-transcript error even when the local database already records which configured host owns that session. Locally, inspecting an active session reports a generic placeholder action (`GENERIC:done`) instead of the real last tool call, and session summaries fall back to a generic placeholder (`"Session activity recorded."`) instead of summarizing the actual task.

### Need

- When `rel check <uuid>` or `rel sessions show <uuid>` targets a session whose recorded host is a different configured machine, transparently query that host and return its live state, last action, and summary (and fail clearly with an unreachable-host error if that host cannot be reached, rather than silently presenting stale cached state as live).
- Extract and display the real last tool/action name and timestamp from session transcripts, never collapsing real tool calls into `GENERIC:done`.
- Generate a concise, real task/activity summary from transcript content instead of the placeholder `"Session activity recorded."` whenever transcript content exists.

### Acceptance

- With a configured remote host stub in a temp config/database where a session UUID belongs to that remote host, both `rel check <uuid>` and `rel sessions show <uuid>` route to the remote host stub and return its fresh live state and last action; if the remote stub fails or times out, both exit non-zero with a clear host-unreachable error instead of claiming stale local state is live.
- For a local session with a synthetic JSONL transcript containing tool calls and user prompt text, `rel check <uuid>` prints the actual last tool name (not `GENERIC:done`), and `rel sessions show <uuid>` returns a summary reflecting the actual prompt/activity (not `"Session activity recorded."`).
- Local sessions on the current host continue to be inspected directly without invoking remote transport.
