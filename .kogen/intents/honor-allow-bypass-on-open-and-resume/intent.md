# Honor allow_bypass on open and resume

Slug: honor-allow-bypass-on-open-and-resume
Model: not applicable — the change only selects harness arguments and environment from one configuration value
Acceptance:
- .kogen/intents/honor-allow-bypass-on-open-and-resume/acceptance.feature
- features/steps/honor-allow-bypass-on-open-and-resume__steps.js

When `allow_bypass = true` is configured, opening or resuming a Claude Code session (interactive or headless) passes bypass permissions with the bypass environment flag instead of falling back to Claude Team's auto mode, and opening or resuming a Codex session passes its bypass flag. Interactive Antigravity sessions stay without the headless bypass flag so they do not enter Auto mode. Without `allow_bypass = true`, every command stays as it is now.

## Decisions
- For Claude Code, bypass is `--permission-mode bypassPermissions` plus the environment variable `CLAUDE_CODE_EVEN_MORE_DANGEROUSLY_SKIP_PERMISSIONS=1` on `rel sessions open`, interactive and `--message` `rel sessions resume`, and headless starts (which already pass the permission mode and gain the variable). (decision: D1, round 1) (constraint: The variable reaches the harness process itself, not only the printed command, also for a resume on another host, with or without tmux.) (evidence: runner/command.go; runner/interactive.go; cmd/rel/main.go; runner/inspect.go; runner/tmux.go) (assumption: the bypass environment flag the request means is CLAUDE_CODE_EVEN_MORE_DANGEROUSLY_SKIP_PERMISSIONS; it also removes Claude Code's prompt for dangerous rm commands) (source: request)
- For Codex, `rel sessions open` and interactive and `--message` `rel sessions resume` pass `--dangerously-bypass-approvals-and-sandbox`; the `codex queue` wake of a Codex session stays as it is. (decision: D2, round 1) (evidence: runner/command.go; runner/wake.go) (assumption: `codex queue` offers no bypass option and queued messages run in the existing thread, so it is not a resume that needs the flag) (source: request)
- Antigravity `rel sessions open` and interactive resume get neither `--dangerously-skip-permissions` nor `--mode auto`; a headless `--message` resume gets `--dangerously-skip-permissions`, as a headless start already does. (decision: D3, round 1) (evidence: runner/command.go) (assumption: a headless Antigravity resume should honor allow_bypass like a headless start) (source: request)
- `rel sessions fork` is neither open nor resume and stays as it is. (decision: D4, round 1) (evidence: cmd/rel/main.go) (source: request)

## Source comparison
- Claude Code open and resume, interactive and headless, bypass permissions and environment flag: addressed (D1).
- Codex open and resume bypass flag: addressed (D2).
- Interactive Antigravity without the headless bypass flag: addressed (D3).
- Auto mode fallback: replaced only when `allow_bypass = true`; otherwise unchanged.

## Tests
- open passes the Claude Code and Codex bypass only with allow_bypass, never to Antigravity: interactive command cases in runner/interactive_test.go (unit)
- interactive and headless resume pass each harness's bypass only with allow_bypass: resume command cases in runner/runner_test.go (unit)
- a headless Claude Code start carries the bypass environment flag only with allow_bypass: start command cases in runner/runner_test.go (unit)
- a resume on another host keeps the environment flag inside the tmux script and its no-tmux branch: ResumeOnOwningHost case with a tmux name in the runner package, running the script through /bin/sh (integration)
- `rel sessions resume` runs the harness with the built environment: a cmd/rel test with a stand-in claude (integration)
- commands without allow_bypass are unchanged: cmd/rel/main_test.go and runner/runner_test.go (existing)

## Feasibility
- none
