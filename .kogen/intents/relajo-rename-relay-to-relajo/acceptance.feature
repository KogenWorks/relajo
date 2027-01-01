# model: none — rename and transition documentation only, with no new state, order, or concurrency
Feature: Rename relay to relajo and coordinate relay.env

  # Acceptance 1: remaining relay references in relajo scripts, docs, and env loading are updated to relajo.
  # Acceptance 2: relay.env transition is documented in README.md; external Studio queue items and local coordination configs outside this repository cannot be inspected from this checkout.
  # Acceptance 3: go test ./... passes (also run by the project's test check).

  Scenario: relajo uses relajo paths, module name, and environment variables
    When relajo-rename-relay-to-relajo: "rel init --dry-run" runs in a fresh home directory
    Then relajo-rename-relay-to-relajo: the output uses ".config/relajo/config.toml" and not "relay"
    And relajo-rename-relay-to-relajo: the Go module is "github.com/KogenWorks/relajo"

  Scenario: README documents the relay.env to relajo.env transition
    Then relajo-rename-relay-to-relajo: "README.md" documents the "relay.env" transition to "relajo.env"
    And relajo-rename-relay-to-relajo: "README.md" notes that "rel" does not load "relay.env"

  Scenario: the Go test suite passes
    When relajo-rename-relay-to-relajo: "go test ./..." runs
    Then relajo-rename-relay-to-relajo: the command exits with code 0
