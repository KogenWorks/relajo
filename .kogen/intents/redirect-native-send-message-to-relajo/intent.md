# Redirect peer send_message to relajo_message

Slug: redirect-native-send-message-to-relajo
Model: not applicable — the change is a stateless allow or refuse answer to one tool call and one added line of injected text
Acceptance:
- .kogen/intents/redirect-native-send-message-to-relajo/acceptance.feature
- features/steps/redirect-native-send-message-to-relajo__steps.js

Incoming peer messages injected by hooks carry a concise hint to reply via relajo_message. The hook that runs before a tool is invoked refuses a native send_message call that targets a Relajo peer session or alias (not a child subagent), with an error pointing to relajo_message. Codex is unchanged. The README is updated: its messaging text describes the hint and the refusal, and its `direct` mode sentence no longer says that no native tool is blocked.

## Decisions
- The refusal is made by `rel hook run pre-tool-use`, the hook that runs before a tool is invoked. The pre-invocation event runs before a model call and carries no tool call, so it stays message injection only (decision: D1, round 1) (evidence: runner/hooks.go; cmd/rel/main.go) (assumption: the request's "pre-invocation hook" means the hook before the tool call; Antigravity's hooks documentation and one shaping run of agy 1.6.7 showed that only PreToolUse receives the send_message call) (source: request)
- The refused native calls are Claude Code `SendMessage` (recipient `to`) and Antigravity `send_message` (recipient `Recipient`). Codex gets nothing, because rel installs no Codex hooks (decision: D2, round 1) (evidence: README.md; runner/hooks.go) (assumption: the two tool and argument names come from vendor documentation and a shaping run of agy 1.6.7) (source: request)
- The installed Claude Code PreToolUse entry matches `SendMessage` as well as `Bash`, in project, global and session-launch settings. The Antigravity hooks gain a PreToolUse matcher group for `send_message`, also in the global named `relajo` hook, whose PreInvocation and Stop handlers stay flat lists (decision: D3, round 1) (evidence: runner/hooks.go; runner/interactive.go; cmd/rel/camel_hooks_cli_test.go) (source: request)
- A refused Claude Code call gets the existing PreToolUse deny answer. A refused Antigravity call gets `{"decision":"deny","reason":...}` and an allowed one `{"decision":"allow"}`. An allowed Claude Code call writes nothing. The reason names the recipient and relajo_message, and the refusal is recorded as a guard denial event like other refusals (decision: D4, round 1) (evidence: runner/hooks.go; runner/hooks_camel.go) (assumption: Antigravity honoured this deny shape in one shaping run of agy 1.6.7) (source: request)
- A Relajo peer is a recipient that this machine's Relajo database knows: an alias that is not cleared, a session id (local or with a cached host) or a job id. The hook opens no SSH connection. Any other recipient is allowed, so a remote peer this machine has never seen, or a harness's own session name or address that Relajo does not hold, is not refused (decision: D5, round 1) (evidence: runner/aliases.go; runner/store.go; runner/locate.go) (assumption: a job id counts as addressing a peer session) (source: request)
- The refusal applies in all session roles, `direct` and `worker` included (decision: D7, round 1) (evidence: README.md; runner/hooks.go) (assumption: direct sessions are refused too, although the README says direct mode blocks no native tools) (source: request)
- The hint is one line in an injected message block that holds a message of kind `message` with a sender, on all hook injection paths. Blocks with only senderless messages or rel's own notifications get none, and wake prompts outside hooks are unchanged (decision: D8, round 1) (evidence: runner/hooks.go; cmd/rel/main.go) (assumption: notifications such as child summaries and finished handoffs are not peer messages) (source: request)
- Shaper choice of names read from Antigravity's hook input: `rootConversationId` is the conversation at the root of the caller's or subagent's tree, and `toolCall.args.Recipient` is the target of `send_message` (decision: D10, round 1) (evidence: runner/hooks_camel.go) (assumption: both names were observed in one shaping run of agy 1.6.7 and are not stated by the request or the repository) (source: request)
- A child subagent is not refused, as the request says "(not a child subagent)", also when its name equals a Relajo alias. A recipient in the caller's own conversation tree is likewise allowed, a subagent's parent included. A Claude Code child subagent is known by the name its caller's `Agent` call gave it (`tool_input.name`) (decision: D11, round 1) (evidence: runner/transcript.go; runner/hooks_camel.go) (assumption: Claude Code names a child subagent through the `name` field of its Agent call) (revises: D9 because a child subagent that shares an alias name must stay reachable) (source: request)

## Source comparison
- "Include a concise reply-via-relajo_message hint on incoming peer messages injected by hooks": addressed by D8 and the two hint scenarios.
- "have the pre-invocation hook reject native send_message calls": addressed by D1 to D4; the event is the one before the tool call.
- "targeting a Relajo peer session or alias": addressed by D5 and the refusal scenarios.
- "(not a child subagent)": addressed by D10, D11 and the two child subagent scenarios.
- "with a clear error pointing to relajo_message": addressed by D4 and the refusal scenarios.

## Tests
- A hook-injected peer message carries the relajo_message hint, and a senderless or notification message does not: add cases for `FormatMessages` in runner/hooks_test.go (unit)
- A native send to an alias, session id or job id is refused in the harness's own answer shape, while an unknown recipient, a child subagent that shares an alias name and the caller's subagent tree are allowed: add cases in runner/hooks_test.go (integration)
- The installed hooks of both harnesses route the native send tool to the refusal: the acceptance scenarios (scenario)
- Existing hook install, guard and camelCase hook behaviour is unchanged: runner/hooks_test.go and cmd/rel/camel_hooks_cli_test.go (existing)

## Feasibility
- Observed during shaping with agy 1.6.7 in a temporary directory: a PreToolUse hook with a matcher received `send_message` with `Recipient` and `Message`, its `deny` decision blocked the call and the model saw the reason, and a subagent's hook payloads carried the parent's conversation id as `rootConversationId`.
