# Review a job blind with another model family

Slug: rel-blind-review-4
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### Review a job blind with another model family

Slug: rel-blind-review-4

Depends-on: rel-usage-and-models-2

### Problem
A reviewer that sees the worker's reasoning, or is the same model family, tends to agree with it.

### Need
rel job artifact <job id> <path> keeps a copy of a file or diff as it is then, in a folder beside the database. rel review --job <id> --harness <claude|codex|agy> starts a fresh reviewer in an empty temporary directory holding only those copies. Its prompt is built with no model call from only the job's promises, those artifacts and a fixed rubric asking it to try to prove the work wrong; it gets no database path, transcript, memory file or message. With --print the prompt is shown and nothing starts. The review is refused, saying what is missing, when the job has no worker session, artifact or promise. A family is anthropic, openai or google: the session's --family, otherwise claude is anthropic, codex openai and agy google. The reviewer's family must differ from every worker session's, otherwise rel refuses and names both.

### Acceptance
1. For a job whose transcript holds a unique marker, rel review --print shows a prompt without it, with the promise words and artifact file names.
2. A review with a harness of a worker's family is refused.
3. The reviewer's directory holds only the artifacts.
