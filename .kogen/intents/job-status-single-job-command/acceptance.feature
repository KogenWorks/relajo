# model: none — a read-only lookup of one stored job, with no new state, order or concurrency
Feature: Show one job's status and details

  Scenario: A finished job prints its status and details
    Given job-status-single-job-command: a job store
    And job-status-single-job-command: a job that has finished printing "the final answer"
    When job-status-single-job-command: I ask for the status of that job
    Then job-status-single-job-command: the command succeeds without help text
    And job-status-single-job-command: the output shows that job with "status=finished, exit_code=0, the final answer"

  Scenario: A finished job on a remote host shows its host
    Given job-status-single-job-command: a job store
    And job-status-single-job-command: a job stored as running on a remote host that reports it failed
    When job-status-single-job-command: I ask for the status of that job
    Then job-status-single-job-command: the command succeeds without help text
    And job-status-single-job-command: the output shows that job with "status=failed, host=worker, exit_code=3, remote-answer"

  Scenario: A running job shows the running state
    Given job-status-single-job-command: a job store
    And job-status-single-job-command: a job that is still running
    When job-status-single-job-command: I ask for the status of that job
    Then job-status-single-job-command: the command succeeds without help text
    And job-status-single-job-command: the output shows that job with "status=running"

  Scenario: An unknown ID is a clear error
    Given job-status-single-job-command: a job store
    When job-status-single-job-command: I ask for the status of job "job-does-not-exist"
    Then job-status-single-job-command: the command fails saying "job-does-not-exist" was not found
