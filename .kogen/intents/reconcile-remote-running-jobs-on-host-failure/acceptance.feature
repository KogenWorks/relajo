Feature: Surface unreachable remote running jobs

  Background:
    Given reconcile-remote-running: a coordinator whose remote host is running one of its jobs

  # Acceptance 1
  Scenario: A running job on an unreachable host is shown as unreachable
    When reconcile-remote-running: the remote host stops answering over SSH
    Then reconcile-remote-running: rel job list shows the job as unreachable
    And reconcile-remote-running: rel job wait returns without waiting for its timeout and reports the job unreachable

  # Acceptance 2
  Scenario: The running coordinator service reconciles the job once the host recovers
    Given reconcile-remote-running: the remote host stops answering over SSH
    And reconcile-remote-running: the coordinator runs rel serve
    And reconcile-remote-running: the stored status becomes unreachable
    When reconcile-remote-running: the job ends on the remote host and the host answers again
    Then reconcile-remote-running: the stored status becomes finished with the remote output
