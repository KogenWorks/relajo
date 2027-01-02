# model: none — only test time limits change; no product state, order or concurrency changes
# The request says: "No behaviour check is removed."
@relajo-tight-test-time-limits
Feature: Relajo tests hold on a loaded host and still catch broken behaviour

  Scenario: 1. The listed tests pass repeatedly on a loaded host
    When relajo-tight-test-time-limits: a developer runs the Go tests 2 times on a host with slow shell startup, slow PID recording and slow SQLite writes
    Then relajo-tight-test-time-limits: no check fails in:
      | brief_and_run_test.go    |
      | wait_test.go             |
      | mcp_wait_timeout_test.go |
      | remote_cli_test.go       |
      | main_test.go             |
      | runner_test.go           |

  Scenario: 2. The job run test still catches broken env, hang window, job timeout and output capture
    When relajo-tight-test-time-limits: a developer runs the runner tests against each of these broken products:
      | jobs lose their env values                  |
      | the hang guard overrides a longer timeout   |
      | job timeouts are ignored                    |
      | job output is not captured in the answer file |
    Then relajo-tight-test-time-limits: every run reports a failed check in "brief_and_run_test.go"

  Scenario: 3. The wait tests still catch a wait that is not woken when a job finishes
    When relajo-tight-test-time-limits: a developer runs the runner tests against each of these broken products:
      | a finishing job does not wake the wait |
    Then relajo-tight-test-time-limits: every run reports a failed check in "wait_test.go" saying:
      | after finish             |
      | after cross-store finish |

  Scenario: 4. The MCP wait test still catches a wait cut off by the tool timeout
    When relajo-tight-test-time-limits: a developer runs the runner tests against each of these broken products:
      | the MCP wait obeys the tool timeout |
    Then relajo-tight-test-time-limits: every run reports a failed check in "mcp_wait_timeout_test.go"

  Scenario: 5. The child process tests still catch a stop that leaves the child running
    When relajo-tight-test-time-limits: a developer runs the CLI tests against each of these broken products:
      | stopping a job leaves its processes running |
    Then relajo-tight-test-time-limits: every run reports a failed check in "remote_cli_test.go" saying:
      | still alive after stop |

  # 6. "Normal go test -race ./... and project checks stay green" is not run here:
  # Kogen runs the configured format, compile, vet, test, release-config and spec checks on the candidate itself.
