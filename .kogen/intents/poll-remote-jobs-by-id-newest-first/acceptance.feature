Feature: Poll remote jobs without truncation

  # model: model.qnt covers a remote host with job history, a new job completing there, and the dispatching host observing it through polling

  Scenario: Waiting on a new remote job while the remote host has 30 older finished jobs
    Given a remote worker host with 30 older finished jobs
    When I dispatch a new job to that remote host and run rel job wait for it
    Then the wait exits 0 and reports the new remote job finished with its output

  Scenario: Bounded job list returns the newest jobs first
    Given a job store holding 25 jobs added one after another
    When I run the bounded rel job list
    Then it shows the 20 newest jobs with the newest first
