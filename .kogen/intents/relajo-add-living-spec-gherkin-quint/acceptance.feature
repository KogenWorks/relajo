Feature: Living specification

  This feature covers the spec gate of relajo, run as `sh spec/check.sh` on a copy of `spec/`.

  Scenario: The spec gate passes and runs the living specification
    Given relajo-add-living-spec-gherkin-quint: a disposable copy of the spec directory
    When relajo-add-living-spec-gherkin-quint: the spec check runs with the Quint calls recorded
    Then relajo-add-living-spec-gherkin-quint: the spec check exits with code 0
    And relajo-add-living-spec-gherkin-quint: every file in "spec/features" parses as Gherkin with at least one scenario
    And relajo-add-living-spec-gherkin-quint: the Quint tests of a model in "spec/quint" ran with a fixed seed and at least one passed
    And relajo-add-living-spec-gherkin-quint: a Quint run of that model checked a safety invariant with a fixed seed and passed
    And relajo-add-living-spec-gherkin-quint: "spec/README.md" mentions "sh spec/check.sh"

  Scenario: A feature file that does not parse fails the gate
    Given relajo-add-living-spec-gherkin-quint: a disposable copy of the spec directory
    Then relajo-add-living-spec-gherkin-quint: the spec check passes before and fails after an unparsable feature file is added

  Scenario: A failing Quint command fails the gate
    Given relajo-add-living-spec-gherkin-quint: a disposable copy of the spec directory
    Then relajo-add-living-spec-gherkin-quint: the spec check passes before and fails after Quint "test" is made to fail
    And relajo-add-living-spec-gherkin-quint: the spec check passes before and fails after Quint "run" is made to fail

  Scenario Outline: The tools are found from an installed Kogen
    Given relajo-add-living-spec-gherkin-quint: a disposable copy of the spec directory
    Then relajo-add-living-spec-gherkin-quint: the spec check passes without KOGEN_NODE, KOGEN_CUCUMBER and KOGEN_QUINT when Kogen is installed <place>

    Examples:
      | place              |
      | on PATH            |
      | under the home dir |

  Scenario: The project checks include the spec gate
    Then relajo-add-living-spec-gherkin-quint: the project checks are:
      | name           | run                               |
      | format         | test -z "$(gofmt -l .)"           |
      | compile        | CGO_ENABLED=0 go build ./...      |
      | vet            | go vet ./...                      |
      | test           | CGO_ENABLED=1 go test -race ./... |
      | release-config | .bin/goreleaser check             |
      | spec           | sh spec/check.sh                  |
