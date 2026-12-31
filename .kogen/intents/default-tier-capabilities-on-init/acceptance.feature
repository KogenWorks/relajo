Feature: Default tier capabilities on setup and load

  # model: none — the request adds defaults and keeps existing rows; job claiming and its limits are unchanged

  Background:
    Given a fresh machine whose cheap tier omits its capability

  Scenario: A tier that omits its capability dispatches on the tier's harness
    When the defaults user spawns a default-tier worker
    Then the stub harness runs the job under the "claude" capability

  Scenario: Setup on a fresh database registers default harness capabilities
    When the defaults user runs initial setup
    Then setup reports a registered "claude" capability
    When the defaults user spawns a default-tier worker
    Then the stub harness runs the job under the "claude" capability

  Scenario: Re-running setup keeps a custom capability limit
    Given the defaults user limits the "claude" capability to 1
    When the defaults user runs initial setup
    And the defaults user runs initial setup
    Then setup reports the "claude" capability limited to 1
    When the defaults user spawns two slow default-tier workers
    Then both workers finish without ever running at the same time
