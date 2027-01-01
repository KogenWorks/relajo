# model: model.qnt
Feature: Fence pre-boot jobs and clear dead sessions

  Scenario: A job from a previous boot is fenced even though its PID still looks alive
    Given a runner that was killed while a job was running whose process id still looks alive
    And the host has rebooted since
    When the daemon starts
    Then the job is failed well within its lease
    And the process holding that id is not signalled

  Scenario: Sessions left working by a reboot become inactive
    Given a working session known only from its hooks
    And the host has rebooted since
    When the daemon starts
    Then the session is listed as inactive

  Scenario: A session whose process died becomes inactive
    Given a started session whose processes were killed without a clean exit
    When the daemon starts
    Then the session is listed as inactive

  Scenario: A session active in this boot stays working
    Given a working session known only from its hooks
    When the daemon starts
    Then the session is still listed as working

  Scenario: The write-ahead log is checkpointed on startup
    Given a database with an uncheckpointed write-ahead log
    When the daemon starts
    Then the write-ahead log is truncated and the data is kept
