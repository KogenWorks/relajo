# "Keep existing single-candidate tier configs, default tier selection, and all other commands unchanged."
Feature: Route a worker tier across a candidate pool

  # Acceptance 1
  Scenario Outline: A pool dispatches the candidate whose weekly window resets sooner
    Given a pool tier "general" listing "claude" then "codex"
    And the pool account "claude" has 80% remaining resetting weekly in <claude> hours
    And the pool account "codex" has 80% remaining resetting weekly in <codex> hours
    When a worker is spawned on pool tier "general"
    Then the pool worker ran only the "<winner>" candidate

    Examples:
      | claude | codex | winner |
      | 100    | 40    | codex  |
      | 40     | 100   | claude |

  Scenario: A pool fails over when the sooner candidate is below the quota floor
    Given a pool tier "general" listing "claude" then "codex"
    And the pool account "claude" has 5% remaining resetting weekly in 40 hours
    And the pool account "codex" has 80% remaining resetting weekly in 100 hours
    When a worker is spawned on pool tier "general"
    Then the pool worker ran only the "codex" candidate

  Scenario: A pool fails over when a candidate's capability is missing
    Given a pool tier "general" listing "claude" needing capability "absent-box" then "codex"
    And the pool account "claude" has 80% remaining resetting weekly in 40 hours
    And the pool account "codex" has 80% remaining resetting weekly in 100 hours
    When a worker is spawned on pool tier "general"
    Then the pool worker ran only the "codex" candidate

  Scenario Outline: Candidate order breaks ties and missing resets
    Given a pool tier "general" listing "<first>" then "<second>"
    And both pool accounts have 80% remaining with <reset>
    When a worker is spawned on pool tier "general"
    Then the pool worker ran only the "<first>" candidate

    Examples:
      | first  | second | reset                  |
      | claude | codex  | the same weekly reset  |
      | codex  | claude | the same weekly reset  |
      | claude | codex  | no weekly reset        |
      | codex  | claude | no weekly reset        |

  # Acceptance 2
  Scenario Outline: A restricted tier never falls over to an unlisted harness
    Given a restricted <syntax> tier "writing" listing only "claude"
    And the pool account "claude" has 5% remaining resetting weekly in 40 hours
    And the pool account "codex" has 90% remaining resetting weekly in 10 hours
    When a worker is spawned on pool tier "writing"
    Then the pool worker waits because "claude" is below the quota floor
    And no harness was started for the pool

    Examples:
      | syntax           |
      | single-candidate |
      | one-entry pool   |

  Scenario: Starting a session with an unlisted harness on a pool is refused
    Given a restricted one-entry pool tier "writing" listing only "claude"
    Then starting a "codex" session on pool tier "writing" is refused
    And no harness was started for the pool

  Scenario: The command line restricts a pool to the named harness
    Given a pool tier "general" listing "claude" then "codex"
    And the pool account "claude" has 80% remaining resetting weekly in 100 hours
    And the pool account "codex" has 80% remaining resetting weekly in 40 hours
    When a background "claude" session is started on pool tier "general"
    Then the pool worker ran only the "claude" candidate

  Scenario: Fleet output shows the candidate pool
    Given a pool tier "general" listing "claude" then "codex"
    Then the pool fleet output lists candidates "claude" then "codex" for tier "general"

  # Acceptance 3
  Scenario: An existing single-candidate tier and its fleet output are unchanged
    Given a restricted single-candidate tier "cheap" listing only "claude"
    And the pool account "claude" has 80% remaining resetting weekly in 40 hours
    When a worker is spawned on the default pool tier
    Then the pool worker ran only the "claude" candidate
    And the pool fleet output shows the single-candidate tier "cheap" on "claude"
