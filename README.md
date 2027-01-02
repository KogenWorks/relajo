# Relajo

Relajo is a local-first tool for running, delegating and tracking AI agent sessions across harnesses (Claude Code, Codex, Antigravity) and your own machines, for any kind of work: one Go binary, `rel`, and a library.

It is at an early stage: expect rough edges and breaking changes.

## Quickstart

1. Install from source. This needs Go 1.27.2; make sure `$(go env GOPATH)/bin` is on your `PATH`.

   ```sh
   git clone https://github.com/KogenWorks/relajo
   cd relajo
   sh scripts/install.sh
   ```

   The script installs `rel` into `GOBIN` when set, else the `bin` directory of the first `GOPATH` entry. On macOS it signs the binary as `dev.kogen.relajo` with `RELAJO_CODESIGN_IDENTITY` when set, else with your first valid `Developer ID Application` certificate; without either, the binary is left as Go built it.

2. Set up this machine. Preview first if you like.

   ```sh
   rel init --dry-run
   rel init
   ```

   `rel init` writes a default `~/.config/relajo/config.toml` (an existing one is kept), probes this host, and for each harness found on `PATH` registers the Relajo MCP server. It also installs hooks for Claude Code and Antigravity; `rel` has no Codex hooks. A harness config file is backed up next to the original before it is changed. It also installs a user-level background service that runs `rel serve` (a launchd agent on macOS, a systemd user unit on Linux), so queued jobs survive closed terminals, killed agents and reboots; `--no-service` skips it. The service is only activated when `HOME` is your account's home directory. It then indexes existing sessions and prints a readiness summary. Running it again is safe.

3. Verify, then chat in your harness as you normally do.

   ```sh
   rel sessions list
   ```

### Interactive sessions

Open a terminal session with an explicit role. `--print` shows the command and environment without running it. `--mode` defaults to `orchestrator`.

```sh
rel sessions open claude
rel sessions open codex --mode direct --print
```

- `orchestrator`: the session delegates through `relajo_spawn`. Native subagents are disabled for Claude Code and Codex (`agy` has no such switch, so `rel` warns), the pre-tool hook denies native subagent tool calls, and the coordinator shell rules apply, including the refusal of direct worker CLI launches and shell sleep polling loops; each refusal points to `relajo_spawn` and `relajo_wait`. `agy` uses the hooks that `rel init` or `rel hook install agy` installs, so run one of them again after upgrading `rel`.
- `direct`: edits, shell commands and native tools are not blocked, except a native send to a Relajo peer (see below).

For Claude Code the hooks are passed to that session only, so no settings file is changed and sessions, usage and messages are tracked. A `claude` or `agy` you start yourself, with the hooks that `rel hook install` installs, also has native subagent tool calls and direct agent launches in the shell refused unless `RELAJO_ROLE=direct` is set. `rel sessions resume` resumes an interactive session in `orchestrator` mode unless you pass `--mode direct`.

When `rel sessions open` or `rel sessions resume` starts an interactive session on a terminal, it first sets the tab title to `<alias-or-short-id> · <harness> (<host>)`. A new `codex` or `agy` session has no id yet, so its label is `new`. `--print`, `--message` and output that is not a terminal get no title.

A session that is not live in `tmux` runs directly in your terminal, without `tmux`, so scrollback, search, selection and `Shift+Enter` are the terminal's own. A remote session is resumed with `ssh -t` and SSH keepalives (`ServerAliveInterval=10`, `ServerAliveCountMax=3`). When `ssh` exits with status `255`, which is a dropped or failed connection, `rel` resumes the same session id again after 2 seconds and keeps trying until the connection holds; press `Ctrl+C` during the pause to stop. Any other exit status ends `rel` without reconnecting.

`rel sessions resume` first looks on the owning host for the session already running in `tmux` (any server socket of your user). If it finds it, `rel` prints a one-line note on how to detach and attaches to it instead of starting the harness again, even when the prompt cache has expired; detaching (`Ctrl-b`, then `d`) or closing the terminal leaves it running. The session is recognized by a `claude`, `codex` or `agy` process in a pane whose arguments carry its session id, so a harness started without one (a `claude` you typed yourself, a new `codex` or `agy` session) is not recognized. `--message` does not attach.

### Session aliases

Give a long-lived session a short name and use it instead of its UUID:

```sh
rel sessions open claude --mode orchestrator --alias outreach
rel sessions start claude --alias distribution -- "plan the next release"
rel sessions alias set factory-manager <session or job id>
rel sessions alias list
rel sessions alias clear outreach
rel message send factory-manager "status?"
```

An alias names one session; giving it to another session moves it. It starts with a lowercase letter, has up to 64 lowercase letters, digits, `-` or `_`, is not a UUID and does not start with `job-`. The `rel check`, `rel sessions`, `rel message` and `rel commitment` commands and the MCP tools accept an alias where they take a session id, and `rel fleet` shows `alias=<name>`. `--alias` on `sessions open` works for `claude` and `agy`. A `claude` session is named at launch. Antigravity assigns its conversation id after launch, so `rel` passes `RELAJO_ALIAS_LAUNCH` to `agy` and the first pre-invocation hook of that launch binds the alias, moving it if another session has it; this needs the `rel` hooks for `agy`. `codex` has neither, so `--alias` is refused there. Agents use `relajo_alias`, or the `alias` argument of `relajo_spawn`.

Aliases are shared with the configured hosts. Setting or clearing one sends the change to every configured host. `rel sessions list` and `relajo_sessions` show the aliases this machine already knows and open no SSH connection; `rel sessions list --refresh` and the `refresh` argument of `relajo_sessions` first ask those hosts for theirs. A command that takes an alias uses the one this machine already knows and opens no SSH connection to look for a newer one; only an alias this machine does not know, or has seen removed, is first asked for on those hosts. Setting or clearing an alias and `rel sessions alias list` also ask them, and `rel serve` does so every minute. A host therefore sees aliases from a machine that cannot reach it once they have been sent, and aliases made on the hosts it configures once it next asks them. The most recent change wins. A host that cannot be reached is reported as a warning and what this machine already knows is used. Aliases also travel with `rel sessions export`, `import` and `sync`. The alias exchange between hosts, also available as `rel sessions export --aliases`, carries only each named session's routing fields and alias records, without summaries, first prompts or pointers. Messaging a session still requires its owning host to be configured here.

To see what a session just said, by alias or id:

```sh
rel sessions tail <session> --turns 2
```

It prints the last user and assistant messages of the transcript (4 turns unless `--turns` says otherwise), with secrets redacted. Consecutive assistant messages count as one turn, and tool calls, tool results and thinking are left out. The output is at most 4000 bytes: long turns are cut in the middle, and at most 12 turns are shown. A session on a configured host is read there over SSH, so `rel` on that host must have `sessions tail`. An unknown session or an unreadable transcript is an error. Agents get the same text from `relajo_sessions` with `tail` set to the alias or id, and optionally `limit` as the number of turns.

### Workers

The MCP server gives agents seven tools: `relajo_spawn`, `relajo_status`, `relajo_stop`, `relajo_message`, `relajo_sessions`, `relajo_fleet` and `relajo_alias`. A tier without `capability` uses its harness name (`claude`, `codex` or `agy`) as the capability. `rel init` registers that capability for each harness used by a tier or found on `PATH`, one job per CPU core; a dispatch registers it too if it is missing. A limit you set with `rel capability add` is kept. A tier may set a short `description = "..."` saying what to use it for; the `relajo_spawn` tool description and `rel fleet` show it. `relajo_message` takes optional `wake`, which wakes an idle target like `rel message send --wake`, and `notify-me`, which opens a handoff so the calling session is notified when the target replies with a message or runs `rel message handoff done <id>`. A reply from the target of an open `notify-me` or `--then-notify` handoff back to the session that sent the tracked message completes the handoff and wakes that session with the reply; a different `--then-notify` session is woken with the completion envelope. A `--needs-owner` message does not complete a handoff. A running service is woken through the Unix socket `<database>.wake.sock` as soon as a local job is queued; if that socket is unavailable, the service finds the job at its next poll (`rel serve --poll`, 100ms by default). Without a running service, each spawned job gets its own detached executor. From a shell:

```sh
rel sessions start claude --background --tier cheap --cwd /path/to/project -- "fix the failing test"
```

Spawned leaf workers do not load the Relajo MCP server by default. Leaf workers are the headless sessions `rel` starts anew: `rel sessions start`, `relajo_spawn` jobs, and `rel`'s own fresh starts and reviews. A headless resume of a leaf worker, whether from `rel sessions resume --message`, `rel sessions retry` or a delivered message, disables the server the same way unless the worker was started asking for it. Orchestrator and interactive resumes keep their MCP setup. To give one worker the server, ask for it at launch with `rel sessions start --mcp` or with `"mcp": true` in `relajo_spawn`:

```sh
rel sessions start codex --mcp -- "delegate the parts of this task"
```

A `claude` worker loads no other configured MCP server either way; a requested one gets the `relajo` server of the running `rel` binary and its database. A `codex` worker is started with `mcp_servers.relajo` disabled; a requested one uses the server that `rel init` registered. An `agy` worker runs as the custom agent `relajo-worker`, which `rel` writes to `~/.gemini/config/agents/relajo-worker.md` before the worker starts and which loads no configured MCP server; a requested one selects no agent.

A named profile scopes one `claude` worker to its role. Define it in the config and select it with `rel sessions start claude --profile <name>` or with `"profile": "<name>"` in `relajo_spawn`:

```toml
[profiles.minimal]
system_prompt = "Answer the task."
tools = []
disallowed_tools = ["Edit", "Write"]
mcp = "none"
skills = false
setting_sources = []
```

Every key is optional. `system_prompt` becomes `--system-prompt`, `tools` becomes `--tools`, `disallowed_tools` is added to `--disallowedTools` (`Agent` is always there), `mcp = "none"` keeps `--strict-mcp-config` and refuses `--mcp`, `skills = false` passes `--disable-slash-commands`, and `setting_sources` (`user`, `project`, `local`, or `[]` for none) becomes `--setting-sources`. A key left out keeps the worker default, including no skills. Without `user`, `project` and `local` settings the worker also runs none of the hooks configured there. An unknown profile, a profile key `rel` does not know, and a profile for a `codex` or `agy` worker are refused before anything starts; a pool tier with a profile uses only its `claude` candidates. A job sent to another host reads the profile from that host's config too. A resumed session does not get the profile again.

Pass an affinity key to reuse a warm worker for related tasks: `rel sessions start claude --alias ledger --reuse -- "..."`, or `alias` with `reuse: true` in `relajo_spawn`. With a pool tier, an alias implies reuse, and the pool prefers the candidate the session used. The session named by the alias is resumed while its prompt cache is warm; a Haiku session then compacts at 100k tokens. Otherwise a fresh session starts with a summary of the old one and takes over the alias. `rel` reports the decision: `stuck` for a stuck session, `bloated` past `cache_max_tokens` (150000 by default), `cold` for an expired cache, a first use, or a session that is running or used another harness, model, directory, host or account, and `warm` for a resume. `sessions start` ends its output with a JSON line of type `relajo_reuse` holding `decision`, `reason`, `session_id`, `cache_read_tokens` and `cache_write_tokens` (`null` when the harness reports none), and a job's result starts with `reuse=<decision> session_id=<id> cache_read_tokens=<n> cache_write_tokens=<n>`.

Do not poll workers on a timer. `rel job wait <job id>...` blocks until all listed jobs end and prints each job's status and final answer as soon as that job ends (`--any`: returns when the first one ends and prints the status of every listed job). `--timeout 90s` limits the wait; the default is the calling session's provider cache window minus 1 minute, after which it prints the progress so far. `relajo_status` accepts several ids, or none for active and recent jobs; the call without an id shows the stored state of remote jobs without SSH. A job's result is the worker's final answer, or its plain output when there is no structured answer.

The MCP instructions ask callers to request this reply shape in each task, and ask a worker that reads them to answer that way. `rel` does not rewrite task text, so a leaf worker without the MCP server only knows the shape if its task says so:

```
status: done
summary: the failing test passes
artifact: /path/to/full-report.md
unknown: whether the fix is needed on other branches
```

When the final answer of a child session has a `status: blocked` or `status: partial` line, its outcome is `blocked` or `partial` once it ends, whatever the summarizer proposes and however its checks ended, and its parent gets the child summary even after a single prompt.

Bulky output goes in a file that `artifact:` points to. A message body over 1500 bytes is also kept out of the receiver's context: when a hook or a wake injects it, the receiving machine writes the whole body to `spilled-messages/<message id>.txt` next to its database and injects a short preview with that path. `rel message send` writes the same file next to its own database as it sends. The stored message stays whole, but `rel message list --full`, `rel message list --limit N` and `rel message inbox` print the same preview and path for such a body, writing the file first when it is missing; read the named file for the whole message. By default `rel message list` shows only the most recent messages, with previews of at most 80 characters, in at most 1500 bytes; `--full` returns every message, and `--limit N` returns the N most recent (0 for all), both with bodies of at most 1500 bytes whole. If the file cannot be written, `rel message send` fails with the error and stores and forwards nothing, `rel message list --full`, `rel message list --limit N` and `rel message inbox` fail with the error, and a delivery fails with the error and leaves the message undelivered.

Reply to peers with `relajo_message`. A hook that injects a message with a sender adds a one-line hint saying so. In Claude Code and Antigravity sessions with `rel` hooks, the pre-tool hook also refuses a native `SendMessage` or `send_message` call whose recipient is a Relajo peer that this machine's database knows: an alias, a session id or a job id. This applies in every session role. Child subagents, the caller's own conversation tree and unknown recipients are not refused. Codex has no `rel` hooks, so nothing changes there.

`rel message send --wake`, `relajo_message` with `wake`, and the wakes of handoff replies and completions wake the target through its harness. The sending process tries at once, so no service is needed, and `rel serve` wakes every such message on a local session that is still undelivered and does not need the owner.

- Claude Code with a recorded messaging socket, outside bypass permission mode: one JSON `user` line is written to the socket, also when the session is mid-turn or its cache has expired, and the message counts as delivered once the line is written. The Claude Code hooks of `rel` record the socket (`CLAUDE_CODE_MESSAGING_SOCKET`) and `permission_mode`; `rel sessions add --peer-socket` sets a socket by hand.
- Claude Code without a recorded socket, with nothing listening on it, or in bypass permission mode: headless resume. A bypass session is never written to.
- Codex: `codex queue --thread <session id> --message <text> --resume`, whether the session is idle or busy.
- Antigravity: headless resume with `agy`. When the shared local CLI server (`~/.gemini/antigravity-cli/daemon/cli-server.json`) is running, only a conversation it reports as `RUN_STATE_IDLE` is resumed, and an error or an answer without a run state fails the attempt. Without that server, the hooks decide.

A resume waits until the session is idle: what the hooks recorded decides (a Stop hook means idle, a running turn means busy), otherwise the transcript does. A resume of a session whose cache has expired continues in a fresh session. A busy target gets the outcome `deferred` from the sender, and `rel serve` wakes it once it is idle. After a failed attempt the sending command returns the error, and `rel serve` tries again after 1 second, doubling up to 1 minute, until the message is delivered by any route. Messages stored by an earlier version of `rel` are not woken.

Each attempt writes two lines to the standard error of the process that makes it (`rel message send`, `rel message handoff done`, `rel mcp` or `rel serve`) and is recorded as a `wake_decision` event:

```
wake attempt message=<id> session=<id> transport=<name>
wake outcome message=<id> session=<id> transport=<name> result=delivered|deferred|failed reason=<text>
```

`reason` is left out of a delivered outcome. A poll by `rel serve` that only finds the target busy is not an attempt and logs nothing.

`rel mcp` works out which conversation makes each call and uses it as the sender of `relajo_message`, as the session that `notify-me` notifies, and as the parent session of `relajo_spawn`, where job notifications go. It reads the thread id Codex sends, the conversation id Antigravity sends, or, under Claude Code, the current session of the parent process (which follows `/clear`). A subagent with its own conversation id is the sender under that id; Claude Code subagents are identified as their session. A `RELAJO_SESSION` you set yourself wins over detection. One that only repeats the Claude Code session at server start, or the parent session of the worker's own job, is used only when nothing is detected. A client that gives none of these signals sends as `RELAJO_SESSION`, or with no sender.

`rel job add` and `rel sessions start --background` record the calling session as the job's parent too. They read `ANTIGRAVITY_CONVERSATION_ID`, `CODEX_THREAD_ID` or `CLAUDE_CODE_SESSION_ID`, in that order, with the same rule for `RELAJO_SESSION`; `rel job add --parent` overrides it. A job does not inherit those three variables from the process that runs it.

The runner that started a job terminates it and marks it failed when it writes no output for 2 hours; `rel serve --hang-timeout 4h` changes that for the jobs the service runs. When `rel serve` starts, a local running job whose process is gone is marked failed at once (an `--idempotent` job is queued again). When `rel serve` is stopped it sends its running jobs SIGTERM, waits up to 5 seconds and then kills their process groups; an interrupted `--idempotent` job is queued again.

`rel job status <job id>` prints one job's status and details, such as its host, exit code and result. It refreshes an unfinished remote job first, and an unknown id is an error. A long result is shortened and names the file that holds all of it.

`rel job retry <job id>` queues a failed job again and prints the new job id. The new job has the same command, working directory, tier, capability and other job settings. Like `rel job add`, it starts no executor of its own, so it runs when `rel serve` picks it up. A job on a remote host is retried on that host.

When a remote host does not answer over SSH, its running jobs show `status=unreachable` with the reason, and queued ones stay queued. `rel job wait` and `relajo_wait` stop waiting once the only jobs still pending are unreachable; `rel job wait` then exits non-zero. An unreachable job is not ended: the next successful poll, by `rel serve` (every minute), `rel job wait`, `rel job list` or `relajo_status` with ids, replaces its status with the one the host reports. SSH connections give up after 10 seconds, and a connected one that stops answering after about 15.

`--capability` and `--host` send the work to a configured remote host. A capability that neither this machine nor a configured host offers is refused with the registered names. A queued job records why it is waiting, and `rel serve` logs startup, dispatch, waits and job ends to stderr.

### Several accounts

With more than one `[accounts.<name>]` for a harness, dispatch and launches take the eligible account whose weekly (or longest) window resets soonest; `prefer` breaks ties and orders accounts with no known reset. Every window must have at least `min_remaining` left (default 0.2), except that a longest window resetting within 24 hours may be spent down to 0.02. `rel meter list`, `rel fleet` and the `rel serve` log show the selected account and why.

`rel serve` (every 5 minutes) and `rel meter list --refresh` refresh the readings of every account. `rel serve` polls meters and remote hosts in the background, so a slow one does not delay dispatch; after it starts, jobs that need an account wait at most 2 seconds for the first readings. A meter command still running after 10 seconds is killed with its child processes. When a meter command fails with `network is unreachable`, as an SSH one can right after boot, `rel serve` logs one warning line and doubles the wait before each further retry of that account, up to one hour. Plain `rel meter list` only reads the stored readings: it marks one older than 10 minutes `stale=true` and shows `last_error` when the account's last refresh failed. `rel meter list --json` prints the same as one JSON object. An account is read from its `home`: Codex session logs, or for Claude the `rate_limit_event` lines saved in `.jsonl` files under an explicitly configured `home`. `rel` does not use account credentials to call a provider. `agy` is read with `agy usage --json`. If the readings are elsewhere, set `meter_command`, which replaces that source:

```toml
[accounts.second]
harness = "claude"
home = "~/.claude-second"
meter_command = "cat ~/meters/second.json"
```

The command runs with `/bin/sh`, gets `RELAJO_ACCOUNT` (and `CLAUDE_CONFIG_DIR` or `CODEX_HOME`), has 10 seconds, and prints:

```json
{"windows": [
  {"window": "5h", "remaining_fraction": 0.8, "reset_at": "2027-01-01T12:00:00Z"},
  {"window": "weekly", "remaining_fraction": 0.4, "reset_at": "2027-01-05T00:00:00Z"}
]}
```

`reset_at` is RFC 3339 or Unix seconds. For `agy`, add `"group"` to each window (`Gemini Models` or `Claude and GPT models`). A failing command leaves that account's last readings in place, is reported as a warning and does not affect other accounts.

An account that authenticates through environment variables needs no `home`. Give it static variables in an `env` table, an `env_command`, or both:

```toml
[accounts.keyed]
harness = "claude"
env_command = "cat ~/keys/claude.env"

[accounts.keyed.env]
ANTHROPIC_BASE_URL = "https://gateway.example.com"
```

These variables are set on the jobs and launches that use the account. `env_command` runs with `/bin/sh` at each launch, has 10 seconds and prints one `KEY=VALUE` line per variable; its lines override `env`. If it fails, times out or prints no variables, the launch fails and the harness is not started. Without `home`, such an account leaves `CLAUDE_CONFIG_DIR` or `CODEX_HOME` as it is; with `home`, both apply. `--print` does not run `env_command` or show these variables.

### Candidate pools

A tier can list several candidates instead of one `harness` and `model`:

```toml
[tiers.general]
description = "coding and research"

[[tiers.general.candidates]]
harness = "claude"
model = "<claude model>"

[[tiers.general.candidates]]
harness = "codex"
model = "<codex model>"
effort = "medium"
```

`harness` and `model` are required in each candidate; `effort` and `capability` default as for any tier. When a queued job is dispatched, a candidate is eligible if its capability has a free slot on this machine and one of its accounts is above the quota floor. Among those, the one whose weekly window resets soonest runs; list order breaks ties, and candidates with no known reset come last. When none is eligible the job waits and records why for each candidate. Nothing outside the list is ever used.

`rel sessions start <harness> --tier <pool>` chooses only among that harness's candidates. A job sent to another host gets its candidate chosen, from this machine's readings, before it is sent.

### Fleet state

`rel fleet` prints, in one read-only call, this machine and the configured hosts with their reachability and used/max slots per capability, the worker tiers with their remaining quota, and the parent-to-child tree of active and recent sessions and jobs, newest first, with status, wait reason and age. Sessions with no activity for 24 hours are left out unless they have an alias or a listed job or session needs them. `rel fleet` and `rel sessions list` answer inactive sessions from the indexed store alone and never search the harness transcript directories for them. Only a session that is still active or whose exit is not yet judged is read, and it is searched for a transcript only while none is recorded. `rel sessions scan`, `rel sessions show` and `rel check` find transcripts. `rel sessions scan` marks subagent and headless transcripts as `worker` and human-started ones as `interactive`, also filling in indexed sessions that have no kind; a transcript that records no origin keeps a blank kind. `--jsonl` prints one JSON object per host, tier, job and session, each with a `type` field. Agents get the same text from `relajo_fleet`. Both show the remote hosts as last probed; `rel fleet --refresh`, or `relajo_fleet` with `refresh: true`, probes them live over SSH. The memory, disk and load readings of this machine are reused for 5 seconds, also across separate `rel fleet` runs; they are kept in `<database>.resources.json`. `rel host list` and `rel capability list` print only the hosts or the slots.

By default `rel fleet`, `rel job list`, `rel sessions find` and `rel sessions list` write at most 1500 bytes, in every output form, leaving out default and empty fields, showing the home directory as `~` and shortening previews. What does not fit is left out and announced: lists say `showing N of M` (`rel job list --json` and `rel sessions list --json` say it on stderr), and `rel fleet` drops tier details before rows. `--full` prints everything. `rel job list --status <status>` lists only jobs that are `queued`, `running`, `finished`, `failed` or `unreachable`, one value per call; any other value is an error. It refreshes unfinished remote jobs first and filters before the limit and the byte bound, so `--limit` and `showing N of M` count matching jobs. An explicit `--limit` on `job list`, `sessions list` and `sessions find`, including `--limit 0`, is not byte capped. `relajo_fleet`, `relajo_status` without ids and `relajo_sessions` without `limit` have the same 1500 byte bound. Other hosts answer `rel fleet` probes with this bound too, unless `--full` is given.

### More machines (optional)

Install `rel` on each machine, then name the others in `~/.config/relajo/config.toml`:

```toml
[hosts.studio]
ssh = "you@studio.local"
capabilities = ["ollama"]
```

The fleet commands ask each configured host for its own state, so `rel` there must be a version that has `rel fleet`. Calls to the same host share one SSH connection, kept for 60 seconds after the last use. A session or worker job id that this machine does not have is looked up on the configured hosts when you check, show or message it, and the answer is remembered. A session recorded under a hostname is routed to the configured host whose SSH destination names that hostname, or whose hostname was learned by `rel sessions sync`, a `--refresh` probe or an earlier lookup; only when none matches does `rel` ask each host for its hostname over SSH. `rel sessions sync <host>` transfers only rows changed since the previous sync, and `rel sessions export --since <timestamp>` does the same by hand.

### Renaming from relay and `relay.env` transition

The `relajo` repository, Go module (`github.com/KogenWorks/relajo`), default config path (`~/.config/relajo/config.toml`), MCP tools (`relajo_*`), and environment variables (`RELAJO_*`) already use the `relajo` name.

`rel` does not load `relay.env` or `relajo.env`; account environment variables are supplied through `[accounts.<name>.env]` or `env_command` in `~/.config/relajo/config.toml`.

For external callers, scripts, and local coordination configs still referencing `relay.env`:

1. Keep `relay.env` readable (for example, symlink or copy it to `relajo.env`) while running sessions still exist.
2. Migrate callers to `relajo.env`, `RELAJO_*` environment variables, and `github.com/KogenWorks/relajo`.
3. Verify no active caller or running session still reads `relay.env`.
4. Remove `relay.env` once migration is verified.

## Development

Go 1.27.2 and, for the race detector, a C compiler are required.

```sh
gofmt -l .
go vet ./...
go test -race ./...
go build ./...
```

## License

[Apache-2.0](LICENSE)
