# Make fleet and MCP fleet under 15 ms and 5 ms

Slug: fast-fleet-narrow-rows-and-probe-cache
Model: not applicable — a read-only view with one time-limited cache and no state transitions
Acceptance:
- .kogen/intents/fast-fleet-narrow-rows-and-probe-cache/acceptance.feature
- features/steps/fast-fleet-narrow-rows-and-probe-cache__steps.js
- features/steps/fast-fleet-narrow-rows-and-probe-cache__driver/main.go

Listing the fleet with `rel fleet` takes less than 15 ms and with the `relajo_fleet` MCP tool less than 5 ms. Get there by reading only the columns the view needs, running the resource probe concurrently with a short cache, and skipping serialization size checks for snapshots that cannot fit. What the fleet view shows does not change, except that the local resource readings can be slightly old.

Where the time goes today: every job row is loaded whole, each job without a stored session id costs one more query, and each call runs `sysctl`, `vm_stat` and `sysctl` one after another.

## Decisions
- The default fleet view reads only the job and session columns it uses, reads job commands only for the jobs it shows, and resolves the sessions of jobs without one query per job; `--full` output is unchanged. (decision: D1, round 1) (constraint: fleetSessionsQuery keeps using its activity and job indexes) (evidence: runner/fleet.go; runner/store.go; runner/fleet_sessions_test.go) (source: request)
- The fleet reuses local resource readings for a short time, including across separate `rel fleet` runs; the lifetime and where the readings are kept are the Build's choice. (decision: D6, round 1) (evidence: runner/fleet.go) (revises: D2 because the request asks for a short cache and fixes neither a lifetime nor a storage place) (source: request)
- The `sysctl` and `vm_stat` probe commands run concurrently with each other and with the store reads, and are still found through `PATH`. (decision: D3, round 1) (evidence: runner/host_resources_darwin.go) (source: request)
- The size bounding rejects a snapshot whose node count alone cannot fit the byte budget without encoding it; bounded output stays the same. (decision: D4, round 1) (evidence: runner/fleet.go; runner/fleet_bound_test.go) (source: request)
- The 15 ms and 5 ms limits are medians of repeated calls on the local host with no `--refresh`, measured on a history of 2000 old sessions and 500 finished jobs. (decision: D5, round 1) (assumption: a median on the local macOS build host with that history is the intended measure) (source: request)

## Source comparison
- addressed: CLI under 15 ms and MCP under 5 ms; the first two scenarios and D5.
- addressed: reading only needed columns for active sessions; D1 and the statement-count scenario.
- addressed: resource probe run concurrently with a short cache; D6, D3 and the last two scenarios.
- addressed: skipping oversized serialization checks; D4, covered by the existing bound test.
- omitted: `--refresh` remote probing and `--full` speed; the request gives no limit for them.

## Scope
Update the Fleet state section of `README.md` to say that local resource readings are reused for a short time.

## Proof size
The Go driver is needed because no existing step measures per-call time on one long-lived MCP server or counts the statements the store runs.

## Tests
- The fleet tree, job links, roles and bounded output stay the same: runner/fleet_bound_test.go, runner/fleet_sessions_test.go and runner/mcp_fleet_test.go (existing)
- Fleet calls stay under their time limits: the two timing scenarios (scenario)
- Store statements do not grow with the job history: the statement-count scenario (scenario)
- Resource readings are reused for a short time and probe commands run concurrently: the two probe scenarios (scenario)

## Feasibility
- The reference implementation passed all five scenarios and the unchanged tree failed all five (medians 22 ms CLI and 15 ms MCP; 18 and 108 statements). (external session run, load average about 15)
- Each of the six wrong implementations, applied one at a time to a fresh copy and run with every step file, reported all five scenarios and failed its named step. (external session run, load average about 19)
- evidence: {"id":"timing-observer","kind":"observer","inputs":["features/steps/fast-fleet-narrow-rows-and-probe-cache__driver/main.go"],"observers":["features/steps/fast-fleet-narrow-rows-and-probe-cache__driver/main.go"],"checks":[{"name":"good","command":"d=$(mktemp -d); printf '#!/bin/sh\\necho ok\\n' > \"$d/rel\"; chmod +x \"$d/rel\"; go run ./features/steps/fast-fleet-narrow-rows-and-probe-cache__driver time-cli \"$d/rel\" unused 50 | awk -F'[:,]' '{ if ($2 < 50) print \"within\"; else { print \"over\"; exit 1 } }'","exit":0,"output":"within\n"},{"name":"bad","command":"d=$(mktemp -d); printf '#!/bin/sh\\nsleep 0.1\\n' > \"$d/rel\"; chmod +x \"$d/rel\"; go run ./features/steps/fast-fleet-narrow-rows-and-probe-cache__driver time-cli \"$d/rel\" unused 50 | awk -F'[:,]' '{ if ($2 < 50) print \"within\"; else { print \"over\"; exit 1 } }'","exit":1,"output":"over\n"}]}
