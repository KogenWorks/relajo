Feature: Report each job as soon as it finishes

  # "Waiting on one job and the any option keep working as they do now."

  Scenario: The first finished job is reported before the slowest job ends
    Given job-wait-stream: three running jobs with different run times
    When job-wait-stream: I wait on all three
    And job-wait-stream: job 1 finishes
    Then job-wait-stream: the result of job 1 is printed while the wait keeps running
    And job-wait-stream: nothing is printed yet for jobs "2 3"

  Scenario: Each later finished job is reported when it ends
    Given job-wait-stream: three running jobs with different run times
    When job-wait-stream: I wait on all three
    And job-wait-stream: job 2 finishes
    Then job-wait-stream: the result of job 2 is printed while the wait keeps running
    When job-wait-stream: job 1 finishes
    Then job-wait-stream: the result of job 1 is printed while the wait keeps running
    And job-wait-stream: nothing is printed yet for jobs "3"

  Scenario Outline: The wait exits only after all listed jobs ended
    Given job-wait-stream: three running jobs where job 1 exits with <code>
    When job-wait-stream: I wait on all three
    And job-wait-stream: job 1 finishes
    And job-wait-stream: job 2 finishes
    Then job-wait-stream: the result of job 2 is printed while the wait keeps running
    When job-wait-stream: job 3 finishes
    Then job-wait-stream: the wait exits with <exit>
    And job-wait-stream: each result is printed exactly once

    Examples:
      | code | exit |
      | 0    | 0    |
      | 7    | 1    |

  Scenario: The any option returns after the first job ends
    Given job-wait-stream: three running jobs with different run times
    When job-wait-stream: I wait on any of the three
    And job-wait-stream: job 2 finishes
    Then job-wait-stream: the wait exits with 0
    And job-wait-stream: jobs "1 3" are reported as running

  Scenario: Waiting on one job prints its result once when it ends
    Given job-wait-stream: three running jobs with different run times
    When job-wait-stream: I wait on job 1 only
    And job-wait-stream: job 1 finishes
    Then job-wait-stream: the wait exits with 0
    And job-wait-stream: the result of job 1 is printed exactly once
