# Sign macOS rel binaries safely

Slug: sign-macos-rel-binary-safe-identity
Model: not applicable — one linear build, sign and move sequence with no lasting state
Acceptance:
- .kogen/intents/sign-macos-rel-binary-safe-identity/acceptance.feature
- features/steps/sign-macos-rel-binary-safe-identity__steps.js

Installed and released macOS `rel` binaries are signed with `--identifier dev.kogen.relajo`, only with an eligible identity. The from-source install always replaces the installed `rel` atomically with a new file; its new command takes the place of `go install ./cmd/rel`, which cannot sign, in the README Quickstart and in the `rel` help text. Release binaries are the ones goreleaser builds. Notarization, hardened runtime, publishing releases and changes to `rel init` or the service are out of scope.

This change edits protected file .goreleaser.yaml: released macOS binaries are signed by a post-build hook of the build.

## Decisions
- Signing identity: a non-empty RELAJO_CODESIGN_IDENTITY is used as given, also when a Developer ID Application certificate exists; otherwise the first valid `Developer ID Application` certificate listed by `security find-identity -v -p codesigning`; otherwise codesign is not run and the binary stays as Go built it. Guarantee: never auto-select Apple Development certificates. (decision: D1, round 1) (assumption: Exercised with stub security output; this host has no real certificates.) (source: request)
- The README keeps the install as the first `sh` block under Quickstart: `git clone`, `cd relajo`, then the install command. The same command replaces `go install ./cmd/rel` in the `rel` root help text. (decision: D4, round 1) (evidence: README.md; cmd/rel/main.go) (source: request)
- A failed identity lookup or signature fails the install or release build; a failed install leaves the installed `rel` unchanged. (decision: D5, round 1) (assumption: an eligible identity that cannot sign should stop the install instead of installing unsigned) (source: request)
- Release signing is a goreleaser `builds` post hook that calls the same signing script as the install, with the built path and target OS, so binaries are signed before goreleaser uses them; linux targets are not signed. (decision: D6, round 1) (evidence: .goreleaser.yaml) (source: request)
- Only darwin targets are signed, with `--identifier dev.kogen.relajo`. The signing tools are run by name, as the repository runs its other system tools, so the caller's environment resolves `security` and `codesign`; without a `security` command and without RELAJO_CODESIGN_IDENTITY nothing is signed. (decision: D7, round 1) (evidence: runner/service.go; scripts/install-goreleaser.sh; spec/check.sh) (assumption: a build host without the security command releases unsigned macOS binaries) (revises: D2 because the signing flags and the way tools are located are stated only as far as the request and the repository convention support them) (source: request)
- The from-source install signs the newly built file before moving it over the installed `rel`, which stays where `go install` puts it (GOBIN when set, else the GOPATH bin directory). Guarantee: Always install via atomic new-inode replacement. (decision: D8, round 3) (evidence: README.md; cmd/rel/main.go) (revises: D3 because the request asks for atomic new-inode replacement, not for a particular script path or staging layout) (source: request)
- `sh scripts/install.sh` is the from-source install: it builds `./cmd/rel` into a temporary directory inside the destination (`go env GOBIN`, else the first `GOPATH` entry plus `/bin`), signs that file, then renames it over `rel`, and removes the temporary directory. Guarantee: Always install via atomic new-inode replacement. (decision: D3, round 1) (evidence: README.md; cmd/rel/main.go) (source: request)

## Source comparison
- Sign installed binaries with `--identifier dev.kogen.relajo`: D1, D7, D8; install and real-signature scenarios.
- Sign released binaries: D6; release scenario.
- Only with Developer ID Application or explicit RELAJO_CODESIGN_IDENTITY: D1; install and explicit-identity scenarios.
- Never auto-select Apple Development certificates: D1; the Apple-Development-only cases.
- Always install via atomic new-inode replacement: D4, D8; all install scenarios. Supersedes `go install ./cmd/rel`.

## Tests
- Identity selection (explicit, Developer ID Application, Apple Development only, none) and the identifier: add `cmd/rel/install_test.go` running the signing step with substitute `security` and `codesign` commands (integration)
- The install replaces `rel` with a new file and keeps the old one when signing fails: add cases in `cmd/rel/install_test.go` running the install command into a temporary GOBIN (integration)
- Release builds sign darwin targets only: the release scenario of this Intent (scenario)
- The release configuration stays valid: the configured `release-config` check (existing)

## Feasibility
- none
