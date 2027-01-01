# Identify the calling session in Relajo MCP

Slug: auto-detect-mcp-caller-session
Model: not applicable — the change picks a sender id from the inputs of each tool call and keeps no state
Acceptance:
- .kogen/intents/auto-detect-mcp-caller-session/acceptance.feature
- features/steps/auto-detect-mcp-caller-session__steps.js

When an agent session calls a Relajo MCP tool, `rel mcp` works out which conversation is calling, with no manual environment setup. That id is the sender of `relajo_message`, the session that `notify-me` notifies, and the parent session of `relajo_spawn`, which is where job notifications go. An explicit sender still wins. Tool names and schemas do not change. The `RELAJO_SESSION`-only lookup `parentSession` in `runner/mcp_tools.go` is removed. Add a short paragraph on this to the Workers section of `README.md`.

A finished, reviewed version of this change is commit `531c9853a4ac40894c23d2fe54b03a06255b58df`, based on `004e907`. Start from it and resolve only the conflict on the current base, which is in `runner/mcp_tools.go`: the base added `wake` and `notify-me` to `relajo_message`. Keep both. The one `message` function gets its sender from the new caller lookup and uses that same value for `notify-me`. The refusal of `notify-me` without any sender keeps its current text, which names `RELAJO_SESSION`. Then add the `notify-me` case to `runner/mcp_caller_test.go` and mention `notify-me` in the README paragraph.

What each harness gives an MCP server, as captured for the finished change from Claude Code 2.1.358, Codex 0.177.3 and Antigravity 1.6.7. The names below belong to the harnesses' side of the protocol, so Relajo must read them exactly as sent; the installed Codex binary contains `threadId` and the installed Antigravity binary contains both `antigravity.google/` keys. The acceptance steps send them as the harnesses do and assert only which session is recorded.

- Claude Code: the server environment has `CLAUDE_CODE_SESSION_ID`, set to the conversation at server start. The `tools/call` `_meta` has no session id. After `/clear` the same server keeps running with the old value, while `<config dir>/sessions/<claude pid>.json` holds the new one in its `sessionId` field. The config dir is `CLAUDE_CONFIG_DIR`, else `$HOME/.claude`, and the claude pid is the server's parent pid.
- Codex: the server environment carries no session variables. Each `tools/call` has `params._meta.threadId`. `_meta.sessionId` is also present and is not used.
- Antigravity: each `tools/call` has `params._meta["antigravity.google/conversation_id"]` and `params._meta["antigravity.google/root_conversation_id"]`. The server inherits whatever `ANTIGRAVITY_CONVERSATION_ID` and `CLAUDE_CODE_SESSION_ID` were around the `agy` process, so neither identifies the `agy` conversation.

Tests that expect no sender or a chosen one must set `MCPServer.HasEnvFunc`, because a test run from inside Claude Code inherits `CLAUDE_CODE_SESSION_ID`.

## Decisions
- The request's guarantee stands: peer messages and notifications always carry the real sender identity while preserving explicit sender overrides. Open limit: a client that gives none of the known signals has no detectable conversation, so its sender stays RELAJO_SESSION or empty as today. (decision: D1, round 1) (evidence: runner/mcp_tools.go) (assumption: no other MCP client needs to be identified) (source: request)
- The detected conversation is taken for each tool call from the first of: _meta.threadId; _meta antigravity.google/conversation_id; for a server that has CLAUDE_CODE_SESSION_ID, the sessionId in the parent process's Claude Code session record, or CLAUDE_CODE_SESSION_ID when that record does not exist. ANTIGRAVITY_CONVERSATION_ID is not read. (decision: D2, round 1) (constraint: a session record that exists but cannot be read or parsed fails the tool call) (evidence: runner/mcp.go; runner/wait.go) (assumption: the harness signals are as captured for the finished change and the Claude Code session record is an undocumented file) (source: request)
- A subagent that has its own conversation id is the sender under that id, not under its root conversation. Claude Code subagents share their session's MCP server and are identified as that session. (decision: D3, round 1) (evidence: runner/mcp.go) (assumption: the calling conversation, not the top-level one, is the wanted sender) (source: request)
- RELAJO_SESSION is an explicit sender override and wins over detection, except when it only repeats what Relajo or the harness set: it equals CLAUDE_CODE_SESSION_ID, or it equals the parent session of the worker job named by RELAJO_JOB. In those two cases the detected conversation wins, and RELAJO_SESSION is used only if nothing is detected. MCPServer.ParentEnv still wins over everything. (decision: D4, round 1) (evidence: runner/serve.go; runner/interactive.go; runner/command.go) (assumption: a RELAJO_SESSION inherited from an outer session that matches neither case counts as chosen) (source: request)
- Detection applies to the relajo_message sender, its notify-me target and the relajo_spawn parent session only. The rel CLI, hooks, worker launch environment and the relajo_wait default timeout are unchanged. (decision: D5, round 1) (evidence: runner/mcp_tools.go; runner/wait.go; cmd/rel/main.go) (source: request)
- Names chosen by the Shaper from what the harnesses send, not stated by the request: the tools/call _meta keys threadId, antigravity.google/conversation_id and antigravity.google/root_conversation_id, and the sessionId field of the Claude Code file sessions/<pid>.json. The root conversation key is never used as the sender. (decision: D6, round 1) (evidence: runner/mcp.go) (assumption: later harness versions keep these names) (source: request)

## Source comparison
- Detect the calling conversation without manual environment configuration: D2, D3 and D6; first scenario.
- Peer messages and notifications carry the real sender: D1 and D5; the scenarios check the message sender, the worker job's parent and the notify-me handoff.
- Preserve explicit sender overrides: D4; the chosen sender rows of the first and third scenarios.
- Rebase conflict resolution on the base that added wake and notify-me: the prose above; third scenario.

## Tests
- each harness is identified from its own signal on every tool call: table test over the three signals in `runner/mcp_caller_test.go` (integration)
- a Claude Code conversation replaced while the server runs becomes the sender: test in `runner/mcp_caller_test.go` that rewrites the session record of `os.Getppid()` between calls (integration)
- a chosen RELAJO_SESSION wins and a value set by Relajo or the harness does not: override cases in `runner/mcp_caller_test.go` (integration)
- notify-me notifies the detected caller: case in `runner/mcp_caller_test.go` (integration)
- wake and notify-me behaviour is unchanged: `runner/mcp_message_test.go` (existing)
- other MCP tool behaviour is unchanged: `runner/mcp_concurrency_test.go`, `runner/mcp_wait_timeout_test.go` and `runner/mcp_reload_test.go` (existing)

## Feasibility
- The finished change with the conflict resolved compiled on the current base and `go test ./runner -run 'MCP|Spawn'` passed in a scratch copy. (probe 1: exit 0)
- The installed Codex 0.177.3 native binary contains `threadId`, and the installed Antigravity 1.6.7 binary contains `antigravity.google/conversation_id` and `antigravity.google/root_conversation_id`. (probe 2: exit 0)
