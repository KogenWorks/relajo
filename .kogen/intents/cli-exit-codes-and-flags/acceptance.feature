# model: none — stateless CLI exit codes and output format flags

Feature: Return real exit codes and standard CLI flags

  Scenario: Waiting on a failed job prints the failure summary and exits non-zero
    Given a temporary rel workspace with a failed job
    When I run rel job wait on the failed job
    Then the command exits with a non-zero exit code and prints the failure summary

  Scenario: Waiting on a running job with a short timeout prints the timeout message and exits non-zero
    Given a temporary rel workspace with a running job
    When I run rel job wait on the running job with a short timeout
    Then the command exits with a non-zero exit code and prints the timeout message

  Scenario: Passing --version prints the same output as the version subcommand and exits zero
    When I run rel with --version and with version
    Then both version outputs match and --version exits with code 0

  Scenario: Passing --json to fleet, sessions list, and job list outputs valid JSON and exits zero
    Given a temporary rel workspace with a capability, job, and session
    When I run fleet, sessions list, and job list with --json
    Then each --json command outputs valid JSON and exits with code 0
