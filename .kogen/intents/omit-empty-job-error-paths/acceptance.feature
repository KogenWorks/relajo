# model: none — output formatting of an ended job; no state, order or concurrency changes
Feature: Omit empty job error paths

  Scenario: A successful job with no stderr does not print error_path
    Given a relajo job queue for checking output path fields
    When a job writing "ok" to stdout and nothing to stderr runs and is waited for
    Then the wait output reports the job as finished
    And the wait output has no error_path field

  Scenario: A short untruncated result does not print answer_path
    Given a relajo job queue for checking output path fields
    When a job writing "ok" to stdout and nothing to stderr runs and is waited for
    Then the wait output reports the job as finished
    And the wait output has no answer_path field

  Scenario: A truncated result with stderr still prints both paths
    Given a relajo job queue for checking output path fields
    When a job writing a 3200 character result and "warning-line" to stderr runs and is waited for
    Then the wait output reports the job as finished
    And the answer_path field names a file holding the full 3200 character result
    And the error_path field names a file holding "warning-line"
