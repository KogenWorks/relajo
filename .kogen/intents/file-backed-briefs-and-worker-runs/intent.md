# Support file-backed briefs and long worker runs

Slug: file-backed-briefs-and-worker-runs
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### Support file-backed briefs and long worker runs

### Problem
Coordinators currently rely on shell wrapper scripts (213 calls in one session vs 0 `relajo_spawn` calls) because `relajo_spawn` lacks file-backed brief input, bounded output with deterministic `answer.txt` and `error.txt` files, custom environment variable passthrough (such as Studio tokens), and 60-minute+ worker timeouts.

### Need
Allow `relajo_spawn` to accept a brief file path, pass custom environment variables, run with a 60-minute+ timeout, and return a bounded summary alongside deterministic paths to the full output and error files.

### Acceptance
- Calling `relajo_spawn` with a `brief_file` path launches the worker with the file's contents without shell-escaping errors.
- Passing custom environment variables makes them available inside the spawned worker process.
- A worker configured with a 60-minute timeout is not cancelled prematurely before 60 minutes.
- When the worker finishes, the status/wait response returns a bounded summary (<=2,500 characters) plus the exact paths to the full output and error files, and propagates non-zero exit codes.
