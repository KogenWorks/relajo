# Rename LaunchAgent label to dev.kogen.relajo

Slug: rename-service-label-dev-kogen-relajo
Model: not applicable — a one-way rename with removal of one file and no meaningful state
Acceptance:
- .kogen/intents/rename-service-label-dev-kogen-relajo/acceptance.feature
- features/steps/rename-service-label-dev-kogen-relajo__steps.js
- features/steps/rename-service-label-dev-kogen-relajo__driver/main.go

Relajo's macOS LaunchAgent service label changes fully from `com.kogenworks.relajo` to `dev.kogen.relajo`, with no compatibility alias. The label, the plist file name `~/Library/LaunchAgents/dev.kogen.relajo.plist` and the `launchctl` service target all use the new name. `rel init` cleanly unloads and removes any existing `com.kogenworks.relajo` plist when installing `dev.kogen.relajo`. The Linux systemd unit does not change.

## Decisions
- The macOS service label is switched fully from com.kogenworks.relajo to dev.kogen.relajo with no compatibility alias; the old label remains only where the old install is removed and in the tests of that removal (decision: D1, round 1) (evidence: runner/service.go) (source: request)
- A failed bootout of the old service is returned as an error, keeps the old plist and does not bootstrap the new service (decision: D3, round 1) (evidence: runner/service.go) (source: request)
- When HOME is not the account's home directory, rel init installs the new plist, deletes the old plist file under that HOME and calls no launchctl, as activation is already skipped there (decision: D4, round 1) (evidence: cmd/rel/init_cmd.go) (source: request)
- rel init --dry-run changes nothing and names the old plist path it would remove; rel init --no-service installs nothing and leaves the old plist alone; the rel init service line names the old plist path when it removes it (decision: D5, round 1) (evidence: cmd/rel/init_cmd.go) (source: request)
- rel init must cleanly unload and remove any existing com.kogenworks.relajo plist when installing dev.kogen.relajo: on macOS the old service is unloaded with launchctl bootout if it is loaded and its plist is deleted without a backup, before dev.kogen.relajo is bootstrapped, also when the new plist is unchanged (decision: D6, round 2) (evidence: runner/service.go; cmd/rel/init_cmd.go) (revises: D2 because D2 fixed where in the code the removal happens, which the request does not state) (source: request)
- rel init must cleanly unload and remove any existing com.kogenworks.relajo plist when installing dev.kogen.relajo: on macOS, when the old plist file exists, ServiceSpec.Activate runs launchctl print gui/<uid>/com.kogenworks.relajo, runs launchctl bootout on that target if it is loaded, and deletes the old plist without a backup, all before bootstrapping dev.kogen.relajo; this also happens when the new plist is unchanged (decision: D2, round 1) (evidence: runner/service.go; cmd/rel/init_cmd.go) (source: request)

## Source comparison
- Addressed: full switch of the label to `dev.kogen.relajo` with no alias (D1).
- Addressed: `rel init` unloads and removes an existing `com.kogenworks.relajo` plist when installing (D3 to D6).

## Proof size
`features/steps/rename-service-label-dev-kogen-relajo__driver/main.go` is a stand-in `launchctl` that remembers which service is loaded and records its calls; the existing stubs do not. The first scenario builds `rel` with `-tags osusergo` so that the account home follows the temporary `HOME` on macOS and `rel init` activates the service against that stand-in, never against the real one.

## Tests
- The launchd label, plist path and service target are dev.kogen.relajo: update `TestServiceActivation` in `runner/service_test.go` (unit)
- A loaded old service is booted out and its plist deleted before the new bootstrap; an unloaded old plist is only deleted: unit test beside the removal code (unit)
- A failed bootout keeps the old plist and skips the new bootstrap: unit test beside the removal code (unit)
- rel init unloads and removes the old agent, --dry-run and --no-service keep it: the acceptance scenarios (scenario)

## Feasibility
- none
