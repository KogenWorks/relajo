# Rel lean sessions 2

Slug: rel-lean-sessions-2
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### Keep agent sessions lean without opting in

Slug: rel-lean-sessions-2

Depends-on: rel-host-dispatch

### Problem
A coordinating agent runs shell commands itself, one runaway command floods its context, what a person asked for is lost at compaction, work counts as done on the agent's word, and every new task reads the same files again.

### Need
These are Claude Code hooks. rel hook install claude adds them to .claude/settings.local.json of the current project, keeping what is there, and rel session start for Claude Code does the same. Once installed they act on every session in that project; there is no switch to turn a session on. rel's state database is the same as before, and the hook's session_id is the conversation id of rel session add.
Coordinator. A session that rel did not start as a worker is a coordinator. Its shell command without the tag # direct is refused in the hook's own reply. A worker (RELAJO_ROLE=worker, which rel session start sets) is not refused. In every session, a shell command that starts another agent (claude -p, codex, agy agentapi new-conversation) is refused, naming relajo_spawn. This is advice to the agent, not a security boundary.
Large output. Tool output over 1 MiB, or spool_bytes in ~/.config/relajo/config.toml, is saved unchanged under ~/.local/share/relajo/spool and the agent gets the path and size; smaller output is left whole. If the hook cannot replace the output, rel adds the path as a note that says so.
Promises. rel promise add <job id> <words> records words a person asked for and prints the id; rel promise done <id> closes it. rel promise add is refused inside a worker. Before compaction the hook records the time on the session and prints the job's open promises word for word, so they go into the summary.
Checks. rel job add takes --check <command>, repeatable. When a job's session stops, the checks run in the hook's cwd and each exit code and the overall pass or fail are stored; rel job list shows pass, fail or unchecked (no checks, or not run yet). The agent's own exit code and text are not used. A pass clears a stuck session.
Forks. rel session base <session> marks a session as a prepared base when its transcript holds a successful file read (Claude Code Read, agy view_file, Codex shell cat, head or sed -n), otherwise it is refused. rel session fork <session>, only for a base, prints and runs claude --resume <id> --fork-session --session-id <new id> or codex fork <id>; agy cannot fork and rel says so. --print only prints. A Claude Code fork is listed as forked from its base.

### Acceptance
1. After rel hook install claude, a new session in the project has its shell command without # direct refused, with no further step; with the tag it runs.
2. A worker's shell command is allowed; claude -p is refused in both kinds of session.
3. A 100,000-byte tool output is left as it is; a 2,000,000-byte one is saved byte for byte and the reply names the file.
4. Before compaction, two open promises are printed word for word and a done one is not.
5. A job with a failing check is listed as check fail although the agent exited 0; passing checks show check pass.
6. rel session fork --print on a base shows the fork command; on a session with no successful read, rel session base is refused.
