# model: none — resume reads one stored record and decides once whether to run the harness; there is no state, order or concurrency
# The request says: "keeping the default safety check intact"
@cold-session-resume-force
Feature: Force-resuming cold sessions

  Scenario Outline: 1. Resume without --force rejects a session with an expired prompt cache
    Given a cold <harness> session last active 65 minutes ago
    When I try to resume the cold session with flags "<flags>"
    Then the cold resume is refused because the session cache expired
    And the <harness> harness was not launched for the cold session

    Examples:
      | harness | flags              |
      | claude  |                    |
      | codex   |                    |
      | agy     |                    |
      | claude  | --model any-model --message continue |

  Scenario Outline: 2. Resume with --force opens the cold session
    Given a cold <harness> session last active 65 minutes ago
    When I try to resume the cold session with flags "<flags>"
    Then the cold resume succeeds without error
    And the <harness> harness was launched once for the cold session

    Examples:
      | harness | flags                      |
      | claude  | --force                    |
      | codex   | --force                    |
      | agy     | --force                    |
      | claude  | --force --model any-model --message continue |
