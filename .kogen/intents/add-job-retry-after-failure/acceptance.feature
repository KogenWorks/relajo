# model: none — retry only inserts a new queued job from a failed one; job states and their transitions are unchanged
Feature: Retry failed jobs

  Scenario: Retrying a failed job queues a new job with the same parameters
    Given a job queue holding a failed job with its own working directory, tier and capability
    When the failed job is retried
    Then a new job ID is printed
    And the new job is queued with the same working directory, tier and capability
    And running the new job runs the original command again in that working directory
