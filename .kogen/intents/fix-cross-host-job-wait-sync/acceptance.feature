Feature: Fix cross-host job wait sync

  # model: model.qnt covers dispatching a job to a remote host, remote completion, and dispatching host wait/list observing completion

  Scenario: Dispatching a job to a remote host and running rel job wait exits when the remote host finishes the job
    Given a dispatching host configured with a remote worker host running rel serve
    When I dispatch a job to the remote worker host via its capability
    And I run "rel job wait" on the dispatching host for that job id
    Then "rel job wait" exits with status 0 and reports the job finished with its remote output
    And "rel job list" on the dispatching host reports the job finished with its remote output
