# Index all harness sessions and search pointers

Slug: fix-session-catalog-and-search
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### Index all harness sessions and search pointers

### Problem
Session scanning and full-text search miss important session data:
- Scanning installed harness transcripts indexes zero sessions for one supported harness even when its transcripts are present on disk.
- Full-text search does not index stored session pointers (such as commit hashes or issue references), so searching for a known pointer returns zero results even though the pointer is visible when inspecting the session.

### Need
Session scanning should discover and index transcripts from all installed supported harnesses, and full-text search should match stored session pointers.

### Acceptance
- Scanning sessions on a machine with transcripts from all supported harnesses indexes sessions for every installed harness, including the previously unindexed harness.
- Inspecting a session that has a stored pointer (for example, `commit:f04953a7`) shows the pointer, and searching for `f04953a7` returns that session.
