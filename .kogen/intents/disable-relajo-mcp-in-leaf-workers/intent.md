# Disable Relajo MCP in leaf workers

Slug: disable-relajo-mcp-in-leaf-workers
Model: not applicable — the change is a per-launch choice with no state that changes over time
Acceptance:
- .kogen/intents/disable-relajo-mcp-in-leaf-workers/acceptance.feature
- features/steps/disable-relajo-mcp-in-leaf-workers__steps.js

Spawned leaf workers should not load the Relajo MCP server by default, saving ~770 prompt tokens and an idle rel mcp process per worker unless explicitly requested. README.md documents the default and how to ask for the server.

## Decisions
- Spawned leaf workers should not load the Relajo MCP server by default; leaf workers are the headless sessions rel starts anew (`rel sessions start`, `relajo_spawn` jobs, and rel's own fresh starts and reviews), while resumed and interactive sessions keep their current MCP setup (decision: D1, round 1) (evidence: runner/command.go; runner/serve.go; README.md) (source: request)
- Claude workers keep `--strict-mcp-config`, which already loads no configured server; a requested worker also gets `--mcp-config` naming the `relajo` server with the running rel binary and its `--db` (decision: D3, round 1) (evidence: runner/command.go; runner/setup.go) (source: request)
- Codex workers get config overrides that disable `mcp_servers.relajo` and also give it a command, so a machine without that registration still starts; a requested worker gets no override and uses the server `rel init` registered (decision: D4, round 1) (evidence: runner/command.go; runner/setup.go) (assumption: codex-cli 0.180.0 was observed to list the server as disabled with these overrides and to fail with `invalid transport` when only `enabled=false` is given for an unregistered server) (source: request)
- rel writes `~/.gemini/config/agents/relajo-worker.md` before it runs an unrequested agy worker, on every path that runs one, so machines set up earlier need no new `rel init` (decision: D7, round 1) (evidence: runner/serve.go; cmd/rel/main.go; cmd/rel/sessions_cmd.go) (revises: D6 because the agent selection replaces the environment marker) (source: request)
- A worker loads the server only when explicitly requested, per launch, from the shell or through `relajo_spawn` (decision: D8, round 1) (constraint: the request survives job queuing, candidate-pool dispatch, remote hosts and job retry) (evidence: runner/mcp_tools.go; runner/pool.go; runner/spawn.go) (assumption: the option is called mcp in both places, as the `--mcp` flag of `rel sessions start` and the boolean `mcp` argument of `relajo_spawn`) (revises: D2 because the names are a choice of this shaping and not part of the request) (source: request)
- An unrequested agy worker runs with `--agent relajo-worker`, a custom agent with `inheritMcp: false` that lists the default agent tools, so agy starts no rel mcp process and loads no Relajo tools; like Claude workers it then loads no other configured MCP server either, and a requested worker selects no agent (decision: D9, round 1) (evidence: runner/command.go; runner/serve.go) (assumption: agy 1.6.7 was observed, with a workspace MCP server, to start it for the default agent and for a custom agent without `inheritMcp: false`, and not to start it with that field; a custom agent that lists no tools had no shell or file tools, and the tool name `swarm` was rejected) (revises: D5 because a per-launch way to skip the server exists, so agy workers can meet the whole request) (source: request)

## Source comparison
- "Should not load by default": addressed for Claude (already true), Codex and agy.
- "Unless explicitly requested": addressed by a per-launch request from the shell and from `relajo_spawn`.
- "~770 prompt tokens": motivation, not a measured bound.

## Tests
- A Codex worker start disables Relajo MCP unless requested: update TestBuildStartCommand in runner/runner_test.go (unit)
- A requested Claude worker names the relajo server and an unrequested one stays strict with no server: runner/runner_test.go (unit)
- An unrequested agy worker selects the lean agent and its file is written before it runs: a runner test (integration)
- A `relajo_spawn` request is kept through candidate-pool dispatch: a test beside the pool tests in runner (integration)

## Feasibility
- none
