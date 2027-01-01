# Living specification

Run the check from the repository root:

```sh
sh spec/check.sh
```

It needs Node, `@cucumber/gherkin` and Quint. It takes them from `KOGEN_NODE`, `KOGEN_CUCUMBER` (a `node_modules` directory) and `KOGEN_QUINT` (the Quint command-line script). Any of these that is unset comes from an installed Kogen: the root of the `kogen` command on `PATH`, otherwise `$HOME/.local/lib/kogen`.

## Features

The files in `features/` describe behaviour the code under `runner/` already has. They are parsed, not executed.

- `worker_run_lifecycle.feature`: claiming, ending, stopping and reaping jobs, the hang guard and shutdown drain, and waking the parent session.
- `session_handoffs.feature`: handoffs, continuation sessions and hook delivery of messages.
- `guardrail_events.feature`: denied and overridden commands, output spooling and stuck workers, with the events they record.

## Quint models

The check covers every `.qnt` file in the repository, including the `model.qnt` files kept with past Intents under `.kogen/intents/`. For each file it runs the model's tests and a simulation of its invariants, both with a fixed seed. The invariants are the names on the file's `// invariant: <name>` lines, or `safety` when it has no such line.

`quint/runner.qnt` models local jobs and handoffs. Its `safety` invariant says that running local jobs stay within the capability limit, a job ends once, a parent is woken at most once per job and a handoff completes once. It also covers the requeue of expired idempotent jobs.
