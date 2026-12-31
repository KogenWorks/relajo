Feature: Worker run lifecycle

  Scenario: The capability limit holds back a queued local job
    Given a capability with as many running local jobs as its maximum
    And a queued local job for that capability
    When the runner tries to claim the job
    Then the job stays queued

  Scenario Outline: A running job ends with the exit code of its command
    Given a running job
    When its command exits with code <code>
    Then the job is <status>

    Examples:
      | code | status   |
      | 0    | finished |
      | 1    | failed   |

  Scenario: A stopped job stays stopped
    Given a running job that was stopped
    When its command exits afterwards
    Then the job stays failed with the result "stopped"

  Scenario: An expired idempotent job is requeued
    Given a running idempotent local job whose lease expired
    When the runner reaps expired leases
    Then the job is queued again

  Scenario: An expired job that is not idempotent fails
    Given a running local job that is not idempotent and whose lease expired
    When the runner reaps expired leases
    Then the job is failed with the result "lease expired"

  Scenario: The parent session is woken once per job
    Given an ended job with a known parent session
    When the runner processes wakes twice
    Then the parent session is woken once
