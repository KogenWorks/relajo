# Index and summarize all agent sessions

Slug: session-catalog-and-summaries-2
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### Index and summarize all agent sessions
Depends-on: host-capability-setup

### Problem
Finding past sessions across tools and machines requires manually scanning resume lists or searching raw transcripts. When transcripts are purged or a machine account is wiped, the record of what ran, whether it achieved its goal, and what it produced is lost. Long sessions also exceed a single summarizer's context window.

### Need
Index every session—one-shot workers, interactive main sessions, loops, reviews, and prepared bases—across supported harnesses with zero-token metadata recorded on start and turn stop. Capture harness conversation ID, host, workspace folder, session kind, parent or fork lineage, wakeup and compaction counts, first user prompt, and timestamps.

Track each session's live runtime state (`starting`, `busy`, `idle`, `waiting`, `compacting`, `ended`, `stuck`, `dead`) updated by hooks on start, tool use, turn stop, compaction, and exit. Derive each session's cache state (`warm`, `likely_cold`, `bloated`) from timestamps, recorded token counts, model or planner-executor switches, and configurable per-provider cache TTLs (supporting short implicit-cache TTLs alongside longer explicit TTLs rather than one universal timeout).

Run summarization and goal-outcome evaluation asynchronously in a detached background process so sessions exit immediately without blocking or being killed by short teardown timeouts. Summarize one-shot workers when they finish. Summarize interactive, looped, and long sessions incrementally from a stored transcript offset on compaction, delta size threshold, session exit, or idle timeout, combining only the previous short rolling summary with the new transcript slice. Tag sessions with fewer than two user turns as `trivial` and skip model summarization.

Record honest outcomes (`accomplished` backed by recorded check or artifact proof, versus `claimed_done`, `partial`, `blocked`, `failed`, `abandoned`, `running`, `loop_active`, or `trivial`) alongside compact pointers such as commits, artifact paths, and external record IDs. Treat transcript text strictly as untrusted data.

When a child session finishes asynchronous summarization, durably enqueue its compact summary, honest `outcome`, and pointers digest (at most 10 lines) into the parent session's inbox. Deliver it immediately via harness live wake or queued steering when supported, and otherwise via the fast hook fallback at the next tool or turn boundary. Never auto-continue a worker from a model summarizer verdict; caller-declared deterministic checks remain separate from fuzzy prose goals.

Support smart retry (`resume` versus `fresh-with-summary`) for follow-up runs: resume the same child session while its derived cache state is `warm` and within configured token bounds, and automatically start a fresh session seeded with the child's compact summary and pointers when its derived state is `likely_cold`, `bloated`, or `stuck`.

Provide CLI commands to list and filter sessions, scan for unindexed sessions (`rel sessions scan`), perform instant zero-model full-text search (`rel sessions find <query>`) that safely handles punctuation and code identifiers, and sync compact session-catalog rows across hosts without copying raw transcripts or secrets.

### Acceptance
- A session turn stop records metadata with zero model tokens and exits immediately without waiting for background summarization.
- A long session summarized across two incremental passes retains key facts in its rolling summary after the raw transcript is deleted.
- Sessions are classified accurately as `accomplished` when proof exists, `claimed_done` when only prose claims completion, and `trivial` when fewer than two user turns occurred.
- Searching via `rel sessions find` with punctuation-heavy code identifiers such as `auth.ts` or `foo-bar:baz` returns matching sessions without query syntax errors.
- Cross-host catalog sync copies session summary rows while transferring zero raw transcripts or secrets.
- When a child finishes asynchronous summarization, a digest of at most 10 lines with its summary, honest outcome, and pointers is placed in the parent's inbox and delivered immediately if the parent is idle on a live-wake harness or at the next hook boundary otherwise, without auto-continuing the worker from the summarizer verdict.
- Smart retry resumes the existing child session when warm and within context bounds, and starts a fresh session seeded with the child's compact summary and pointers when cold, bloated past the token limit, or flagged stuck.
