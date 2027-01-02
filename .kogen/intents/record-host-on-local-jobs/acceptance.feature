# model: none — the host shown is a single value per job; there is no state, order or concurrency
@record-host-on-local-jobs
Feature: Jobs show the machine they ran on

  Scenario: A local job shows this machine's name
    Given a host-recording machine
    When a local job is started
    Then the job list shows this machine's name as the job's host

  Scenario: A job on a remote host shows that host's name
    Given a host-recording machine
    When a job is started on the remote host "faraway-host"
    Then the job list shows "faraway-host" as the job's host
