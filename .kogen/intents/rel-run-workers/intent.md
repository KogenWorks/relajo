# Run agent workers through rel

Slug: rel-run-workers
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### Run agent workers through rel

Slug: rel-run-workers

### Problem
rel only prints help. Workers start with the harness's own subagent tool: no record, no limit on model or depth, no crash recovery, nobody woken when work ends.

### Need
Output. rel version reports the release tag (goreleaser's main.version), else dev. Every listing and finding is one line, path:line:col: level: message (error, warning or note; with no file, the thing's name and 0:0), then <n> errors, <n> warnings, <n> notes. With --jsonl each finding is an object with path, line, column, level, message, then one with errors, warnings, notes. A value another program reads (id, command, prompt) is printed alone. A refusal is such an error and exits non-zero.
State. One SQLite database, WAL, busy timeout 5000 ms, at --db, else db = "<path>" in ~/.config/relajo/config.toml (the user file), else ~/.local/share/relajo/relajo.db, created if missing, with seven tables: hosts, capabilities, meters, sessions, jobs, messages, promises. Sessions and jobs carry a namespace (--namespace, else default). No write lock is held while a process starts or a network call runs.
Jobs. rel capability add <name> --max <n>; rel job add --capability <name> -- <command> prints the id and keeps the current directory; rel job list (--namespace filters); rel job stop <id>. rel serve admits queued jobs in order, up to the maximum per capability, each in its directory and own process group, recording exit code and result: 0 is finished (not verified), else failed. Stop ends the whole group. A running job's lease is renewed by heartbeat (60 seconds, or rel serve --lease). An expired one, seen at daemon start or by a later rel job command, marks the job failed, or queued again if added with --idempotent, and kills its group only if the recorded process start time still matches.
Sessions. rel session add <transcript> --harness <claude|codex|agy> --id <conversation id> (optional --job, --family) records host, start time (first entry), namespace; a known id is updated; rel session list shows them. <session> is that id. rel check <session> reads the harness's JSON Lines transcript (entry fields: Claude Code type, subtype, timestamp, message, toolUseResult; Codex timestamp, ordinal, type, payload, metadata; agy step_index, source, type, status, created_at, tool_calls) and prints last action, time and state: working (last entry under five minutes old), idle, or stuck (same tool call, same error, three times in a row, or three compactions with no tool call between). Stuck clears only on later tool progress or rel session checked <session> pass.
Resume. rel session resume <session> [--message <next prompt>] prints and runs claude --resume <id>, codex resume <id> or agy --conversation <id>; --print only prints.
Spawn. rel session start <claude|codex|agy> [--model <name>] -- <prompt> records and starts a session with the harness's subagent tool off (claude --disallowedTools Agent, codex -c features.multi_agent=false; agy has no switch, so rel warns) and, for Claude Code, ENABLE_PROMPT_CACHING_1H=1. It chooses Claude Code's --session-id and sets it as RELAJO_SESSION; Codex and agy sessions are added by hand with rel session add, and rel says so. --print only prints. rel mcp is an MCP server on stdio with one tool, relajo_spawn(task, tier: local, cheap or review; default cheap). It queues a job running rel session start with the tier's harness and model, records the caller's RELAJO_SESSION, if set, as parent, and returns the job id at once. The user file's [tiers.<name>] tables give harness, model, capability; a missing table or capability is refused, never inheriting the parent's model. A spawn from deeper than warn_depth (default 1; first session is 0) runs, with a warning in the reply and job listing.
Permissions. Safe mode by default (claude --permission-mode default, codex --ask-for-approval on-request, agy --mode auto). Only allow_bypass = true in the user file skips them (bypassPermissions, --dangerously-bypass-approvals-and-sandbox, --dangerously-skip-permissions). rel session start refuses those flags and --bypass; so are RELAJO_ALLOW_BYPASS and extra relajo_spawn arguments, naming the user file.
Wake. When a spawned job finishes or fails, rel serve resumes its parent once with the job id and result. It also pings once, asking a short reply, a session with no finished or failed job of its own whose transcript has had no entry for 55 minutes (warm_after_minutes); no second ping until other new entries.

### Acceptance
1. rel version prints rel:0:0: note: version dev and the counts line, and two objects with --jsonl.
2. At maximum 1, jobs added by two processes at once both appear; the second runs only after the first, also across a rel serve restart.
3. A job exiting 3 is listed failed with that code; rel job stop leaves no child process alive.
4. With --lease 2s and rel serve killed, the job is listed failed, or queued if idempotent; a process with another start time is never signalled.
5. rel check reports state for a sample transcript of each harness with networking off, and both stuck patterns.
6. rel session resume --print shows each harness's command.
7. A tier with no table is refused; rel session start --print shows subagents off, safe mode, and skipping only with allow_bypass = true; the refused inputs are refused.
8. A relajo_spawn job gets one-hour caching, and when it ends its parent is resumed once with its result.
9. A session idle 55 minutes gets one ping, not two; one whose job ended gets none.
