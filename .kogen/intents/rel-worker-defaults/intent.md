# Start workers lean and keep them visible

Slug: rel-worker-defaults
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### Start workers lean and keep them visible

Slug: rel-worker-defaults

Depends-on: rel-run-workers

### Problem
Workers start in a mode that stops to ask and get every tool, server and long prompt. Any effort can be asked for, Haiku grows past 100k tokens, nobody sees what a worker is doing, and idle sessions are pinged or resumed even when their cache is gone.

### Need
These replace what rel does today; the old defaults and the old ping go.
Auto mode. rel session start uses each harness's auto mode: claude --permission-mode auto, codex --approve-for-me, agy --mode auto. Skipping permissions still needs allow_bypass = true in the user file.
Effort. rel session start and a tier table take effort low, medium or high, low when not given, and always pass it: claude --effort, agy --effort, codex -c model_reasoning_effort=<level>. xhigh and max are refused in both places.
Lean launch. A Claude Code worker starts with --tools Bash,Read,Edit,Write --strict-mcp-config --disable-slash-commands and --system-prompt holding a few lines in place of the default prompt. Codex and agy get no lean flags. A Haiku worker also gets CLAUDE_CODE_AUTO_COMPACT_WINDOW=100000.
List. Every worker rel starts is listed, with no rel session add by hand: rel takes the Codex thread id from codex exec --json (thread.started) and the agy conversation id from agy --print --output-format json or stream-json, and finds the transcript by that id. rel session list reads each session's transcript, never messaging it, and shows its last action, that action's time and its state: working, idle, stuck, gave up or ended. For a worker rel started, once its process has exited the state is gave up if its transcript holds no successful tool result (Claude Code tool_result without is_error, Codex command or tool output with exit 0, agy step with status DONE and a tool call), else ended. Other sessions keep working, idle or stuck. rel session stop <session> ends the whole process group of a worker rel started.
Waits. While a session waits for a job it spawned, rel serve pings it once before each hour of its cache ends (at 55 minutes without a transcript entry), asking a short reply. No other session is pinged.
Cache gone. A session whose transcript has had no entry for 60 minutes is never messaged: rel session resume refuses it, and when its job ends rel serve starts a fresh session of the same harness instead, given the old session's first prompt, its directory, the old transcript's path, the job id and the result.

### Acceptance
1. rel session start --print shows auto mode for each harness.
2. --effort xhigh or max, and a tier table with either, are refused; with no effort --print shows low.
3. rel session start --print for Claude Code shows only the file and shell tools, no MCP servers or slash commands and the short system prompt; with a Haiku model it also shows the 100000 window.
4. A started codex or agy worker appears in rel session list without rel session add.
5. rel session list shows last action, time and state for each session, including gave up for an exited worker whose transcript has no successful tool result, and ended for one that has.
6. rel session stop leaves no process of that worker alive.
7. A session waiting on an unfinished job is pinged after 55 quiet minutes and again after the next 55; a session waiting on nothing is not.
8. When a job ends for a parent quiet over 60 minutes, the parent is not resumed and a fresh session starts with those five things.
