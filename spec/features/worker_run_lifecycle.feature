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

  Scenario: A job whose process died is released when the service starts
    Given a running local job that is not idempotent and whose process is gone
    When the service starts
    Then the job is failed without waiting for its lease to expire

  Scenario: A job that stays silent past the hang guard fails
    Given a running job that writes no output for longer than the hang guard
    When the runner supervises the job
    Then its process group is terminated and the job is failed

  Scenario: Stopping the service does not wait for a job that ignores the stop signal
    Given a running job that ignores the stop signal
    When the service is stopped
    Then the job is killed after the drain window and the service exits

  Scenario: A job from a previous boot is fenced when the service starts
    Given a running local job claimed before the host rebooted
    When the service starts
    Then the job is failed, or queued again when idempotent, without signalling any process

  Scenario: Dead working sessions become inactive when the service starts
    Given a local session marked as working whose process is gone or predates the boot
    When the service starts
    Then the session is no longer marked as working

  Scenario: The database write-ahead log is checkpointed when the service starts
    Given a database with an uncheckpointed write-ahead log
    When the service starts
    Then the log is checkpointed and truncated

  Scenario: The parent session is woken once per job
    Given an ended job with a known parent session
    When the runner processes wakes twice
    Then the parent session is woken once

  Scenario: A held queued job says why it has not started
    Given a capability with as many running local jobs as its maximum
    And a queued local job for that capability
    When the runner tries to dispatch the job
    Then the job stays queued with a wait reason naming the capability

  Scenario: A wait is recorded when its cause changes, not on every tick
    Given a queued local job held back by a quota floor or a host headroom floor
    When the runner tries to dispatch the job many times
    Then one wait event is recorded until the account reset or the violated floor changes

  Scenario: Jobs of one tier share a meter wait
    Given two queued local jobs of one tier whose accounts are all below the quota floor
    When the runner tries to dispatch them many times
    Then one meter wait event is recorded until the reason changes or a job of the tier is dispatched

  Scenario: Queueing a local job wakes the running service
    Given a running service
    When a local job is queued
    Then the job is dispatched without waiting for the next poll

  Scenario: The service polls for queued jobs when its wake socket is unavailable
    Given a running service whose wake socket cannot be created
    When a local job is queued
    Then the job is dispatched at a following poll

  Scenario: A slow meter or remote host does not hold up dispatch
    Given a meter command and a remote host that do not answer
    When the service runs with a queued local job
    Then the job is dispatched without waiting for them

  Scenario: A parent that does not answer does not hold up dispatch
    Given a parent notification that is still waiting on a busy parent session
    When a running job times out with another job queued behind it
    Then the queued job is dispatched at the following poll

  Scenario: A meter that cannot reach the network is retried less often
    Given a meter command that fails because the network is unreachable
    When the service polls the meters
    Then one warning line is logged for the account
    And the wait before each further retry of that account grows up to a limit

  Scenario: A queued job is stopped by its id
    Given a queued job
    When it is stopped with the job command or the stop tool
    Then the job is failed with the result "stopped"

  Scenario: An unknown capability is refused before a job is queued
    Given a capability that neither this machine nor a configured host offers
    When a job or worker asks for it
    Then the request fails naming the registered capabilities
    And no job is queued

  Scenario: A failed job is retried as a new job
    Given a failed job
    When it is retried with the job command
    Then a new job is queued with the same command, working directory, tier and capability
    And the failed job stays failed

  Scenario: A running job on an unreachable host is shown as unreachable
    Given a running job on a remote host
    When the host does not answer a poll
    Then the job is unreachable with a reason naming the host
    And waiting for it returns without waiting for its end

  Scenario: An unreachable job takes the remote status when the host answers again
    Given an unreachable job
    When the host answers a poll
    Then the job has the status the host reports
