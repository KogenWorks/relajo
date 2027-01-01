# Wake idle sessions on peer message

Slug: wake-idle-sessions-on-peer-message
Model: .kogen/intents/wake-idle-sessions-on-peer-message/model.qnt invariants=oneAttemptInFlight,noAttemptAfterDelivery seed=1 samples=200 steps=10
Acceptance:
- .kogen/intents/wake-idle-sessions-on-peer-message/acceptance.feature
- features/steps/wake-idle-sessions-on-peer-message__steps.js

When a peer message arrives with wake enabled, `rel serve` must wake idle target sessions instead of waiting indefinitely for a PreInvocation tool hook. Each harness is woken through its native live delivery or wake path: Claude Code Unix socket, Codex queue, Antigravity RUN_STATE_IDLE check plus resume. Log every wake attempt and outcome. Job-completion wakes, idle pings, child summaries and delivery of messages sent without wake are unchanged.

This replaces two behaviours: an interactive Claude session without a usable socket (none recorded, or bypass permissions) is no longer left in the hook inbox, and a wake for a Codex session no longer reports "codex has no message delivery yet".

## Interfaces

- Claude Code socket: the Claude hooks of `rel hook run` record the hook environment variable `CLAUDE_CODE_MESSAGING_SOCKET` as the session's peer socket, and the hook input field `permission_mode` as its permission mode. Only Claude hook payloads record them. `rel sessions add --peer-socket` keeps working.
- Socket wire format: connect to the Unix socket, write one newline-terminated JSON line `{"type":"user","message":{"role":"user","content":"<payload>"}}`, close. No auth line. The payload is the existing wake payload (spilled body preview when long, plus `[message_id:<id>]`).
- Codex: `codex queue --thread <session id> --message <payload> --resume`, with the rollout file name form of the id reduced to its UUID as resume does today.
- Antigravity run state: the shared local CLI server publishes `$HOME/.gemini/antigravity-cli/daemon/cli-server.json` with `port` and `csrfToken`. `rel` sends `POST http://127.0.0.1:<port>/jetski.product.v1.ConversationService/GetConversation` (Connect protocol, `Content-Type: application/json`, header `X-Codeium-Csrf-Token: <csrfToken>`, body `{"conversationId":"<id>"}`) and reads `state.runState` of the returned conversation, one of `RUN_STATE_UNSPECIFIED`, `RUN_STATE_IDLE`, `RUN_STATE_RUNNING`, `RUN_STATE_CANCELLING`.
- Antigravity and Claude resume: the existing headless resume commands.
- Log: each attempt writes to the attempting process's standard error one line containing `wake attempt` and then one containing `wake outcome`, both with `message=<id>`, `session=<id>` and `transport=<name>`; the outcome line adds `result=delivered`, `result=deferred` or `result=failed` and, unless delivered, `reason=<text>`. The attempting process is `rel message send`, `rel message handoff done`, `rel mcp` (never on its standard output) or `rel serve`. Each attempt is also recorded as a `wake_decision` event.

## Decisions
- `rel serve` must wake idle target sessions instead of waiting indefinitely for a PreInvocation tool hook. (source: request)
- Log every wake attempt and outcome. An attempt is the wake a send asks for, or a delivery or launch that `rel serve` starts; a poll by `rel serve` that only finds the target busy sends nothing and is not an attempt. (source: request)
- The immediate wake by the sending process is kept, so wake works without a service. A message sent with wake stores that fact (new message column, schema version raised), and `rel serve` wakes every such message on a local session that is still undelivered and does not need the owner. Messages stored before this change are not woken. (evidence: runner/handoffs.go; README.md; runner/store.go) (source: request)
- The sender and `rel serve` claim a message atomically before launching anything, so only one attempt is in flight for it. The claim names its process and is released when the attempt ends or that process is gone. `rel serve` runs wakes outside its scheduling loop, one at a time per session. (evidence: runner/serve.go) (source: request)
- A failed attempt, by the sender or by `rel serve`, leaves the message undelivered and `rel serve` tries again, first after 1 second and doubling up to 1 minute, until the message is delivered by any route. The sending command still returns the error as today. (evidence: runner/handoffs.go; runner/serve.go) (source: request)
- A busy target gets outcome `deferred` from the sender, and `rel serve` wakes it when it is idle. (evidence: runner/handoffs.go) (source: request)
- Claude and Antigravity idle and busy without a server run state: when the harness hooks recorded a runtime state for the session, that state decides (a Stop hook means idle, a running turn means busy, an ended or dead process is not busy). Otherwise the current transcript decides, as today. (evidence: runner/catalog.go; runner/hooks.go; runner/transcript.go) (source: request)
- A Claude session of any kind with a recorded socket and a non-bypass permission mode gets the message on that socket, also when it is mid-turn or its cache has expired, because Claude Code starts a turn for an idle session itself. The message is marked delivered once the line is written. The names `CLAUDE_CODE_MESSAGING_SOCKET` and `permission_mode` are the ones Claude Code gives its hooks (https://code.claude.com/docs/en/cross-session-messaging). (assumption: a completed write counts as delivered; Claude Code sends no acknowledgement, and a receiver whose `crossSessionInbound` setting holds or refuses messages cannot be detected) (source: request)
- A Claude session with no recorded socket, with nothing listening on it (the socket attempt is logged as failed first, then the resume is attempted), or in bypass permission mode is woken by headless resume. A bypass session is never written to, because Claude Code holds such a message for approval and may drop it. A connection that succeeds and then fails to write is a failed attempt with no resume. (evidence: runner/handoffs.go) (source: request)
- A Codex session is woken with `codex queue --thread ... --message ... --resume` whether idle or busy, and also when its cache has expired; the queue holds the message for a busy thread. The codex warning on `rel message send` and `relajo_message` appears only when the codex message was not delivered. (evidence: runner/handoffs.go; cmd/rel/main.go; runner/mcp_tools.go) (assumption: a zero exit of `codex queue` counts as delivered, also when Codex warns that the resume failed) (source: request)
- Antigravity RUN_STATE_IDLE check plus resume: before an Antigravity resume, the sender and `rel serve` read the conversation's run state from the shared local CLI server as described under Interfaces. Only `RUN_STATE_IDLE` is resumed, with `agy --print <payload> --conversation <id>`; another run state is busy, whatever the hooks recorded. A server that answers with an error or without a run state makes a failed attempt with no resume. (evidence: runner/command.go) (assumption: the shared server serves this conversation service; the route comes from the installed agy binary's own descriptors and was not called on a signed-in server) (source: request)
- Open limit of the receiver: when there is no `cli-server.json` or nothing listens on its port, there is no run state to read, and the hook-recorded state decides as for Claude. (assumption: conversations without a running shared server may be judged by their hooks) (source: request)
- Claude and Antigravity resume wakes keep the existing fresh-session continuation when the cache has expired. (evidence: runner/handoffs.go; README.md) (source: request)
- A message for a session on another host is still forwarded with `--wake`; that host's sender and `rel serve` wake it. (evidence: runner/handoffs.go) (source: request)

## Source comparison
- "When a peer message arrives with wake enabled": addressed by the stored wake flag; covers `--wake`, `relajo_message` `wake`, and the wakes of handoff replies and completions.
- "rel serve must wake idle target sessions": addressed by the `rel serve` scenarios, including retry after a failed attempt.
- "instead of waiting indefinitely for a PreInvocation tool hook": addressed by the resume fallback and `rel serve`. Hook delivery stays as a second route.
- "Claude Code Unix socket", "Codex queue": addressed under Interfaces.
- "Antigravity RUN_STATE_IDLE check plus resume": addressed under Interfaces and in its decision; the case without a running server is the open limit.
- "log every wake attempt and outcome": addressed by the Log interface.

## Tests
- Transport choice (bypass and socketless Claude resume, socket for any Claude session kind, codex queue): update the cases of `TestSelectAndExecuteSafeWakeTransport` in `runner/handoffs_test.go` (unit)
- Socket wire format, nothing listening, and write failure: a test against a local Unix listener in `runner/` (integration)
- Antigravity run state read (idle, running, server error, no server): a test against a local HTTP server in `runner/` (integration)
- Claim, release of a dead owner's claim, retry delays and logging by `rel serve`: tests of the server's message wake pass with a stub resume runner in `runner/` (integration)
- Hooks record the Claude socket and permission mode: a case in `runner/hooks_test.go` or `cmd/rel/` (integration)
- Codex warning only when undelivered: the existing no-wake case in `cmd/rel/messages_cli_test.go` keeps passing (existing)
- Wake through each harness from the CLI and from `rel serve`: the acceptance scenarios (scenario)
- Living specification: add a scenario to `spec/features/session_handoffs.feature` for `rel serve` waking a deferred message once the session is idle, and describe the wake paths, the log lines and the socket recording in `README.md` (existing)

## Feasibility
- Claude Code 2.1.358 carries an example of the socket protocol (an optional auth line, then a JSON `user` line), and its documentation at https://code.claude.com/docs/en/cross-session-messaging says the auth line is optional on macOS and Linux, idle sessions start a turn, and bypass sessions hold messages. No message was sent to a live session.
- `codex queue --help` of codex-cli 0.177.3 lists `--thread`, `--message` and `--resume`. No message was queued on a real thread.
- `agy server status` of agy 1.6.7, run against a local stand-in server, read `daemon/cli-server.json` and called it over Connect with `X-Codeium-Csrf-Token`. The binary's descriptors define `ConversationService/GetConversation` and `RunState`. A real shared server needs a signed-in account and was not called.
