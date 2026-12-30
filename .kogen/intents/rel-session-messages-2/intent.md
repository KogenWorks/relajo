# Send messages between agent sessions

Slug: rel-session-messages-2
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### Send messages between agent sessions

Slug: rel-session-messages-2

Depends-on: rel-lean-sessions-2

### Problem
There is no way to tell a running agent something before it finishes, agents cannot answer each other, and nobody is told when a worker is stuck.

### Need
rel message send <session or job id> <text> stores a message for any listed session, started by rel or added by hand, or for a job's session, and prints its id. Run inside a session with RELAJO_SESSION, that session is recorded as sender, so the receiver can reply to it the same way.
Delivery. Every undelivered message is handed to the receiver by hook at the start of its next turn and after its next tool call, then marked delivered. Claude Code uses UserPromptSubmit and PostToolUse, which rel hook install claude now adds too. agy uses PreInvocation and, to hand over before it goes idle, Stop, in .agents/hooks.json, added by rel hook install agy. Codex has no delivery yet and send says so.
Wake. By default a message waits for the receiver's next turn and costs no extra turn. With --wake an idle session is resumed with it. A session whose cache is gone (no transcript entry for 60 minutes) is never resumed: with --wake, rel starts a fresh session of the same harness given the old session's first prompt, its directory, the old transcript's path and the message; without --wake the message waits.
rel message list, with optional --session <id>, shows id, sender, receiver, text and delivered or undelivered.
Stuck. rel serve checks running workers' transcripts once a minute without messaging them. When one becomes stuck or gave up, its parent gets one message naming the session and its last action.

### Acceptance
1. A message to a Claude Code session and one to an agy session are each delivered once, at the next turn start or tool call, and listed delivered.
2. A receiver can reply to the sender with rel message send, and the reply reaches it.
3. Without --wake an idle session takes no turn; with --wake it is resumed with the message.
4. With --wake to a session quiet for over 60 minutes, it is not resumed and a fresh session starts with those four things.
5. A worker that becomes stuck produces one message to its parent, not one a minute.
