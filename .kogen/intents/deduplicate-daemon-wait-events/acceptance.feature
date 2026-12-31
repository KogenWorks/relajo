Feature: Deduplicate daemon wait events for queued jobs

  # "Preserve prompt dispatch once the queued job is unblocked."

  Scenario: An unchanged wait reason is recorded at most once across many ticks
    Given a queued job blocked by a quota floor and another blocked by a host headroom floor
    When the daemon runs for more than thirty ticks
    Then each blocked job has recorded at most one wait event

  Scenario: A changed wait reason is recorded and the unblocked job dispatches
    Given a queued job blocked by two quota windows that reset one after the other
    When the daemon runs until the first window has reset
    Then a second wait event is recorded for the new wait reason
    And the job dispatches promptly once the second window has reset
