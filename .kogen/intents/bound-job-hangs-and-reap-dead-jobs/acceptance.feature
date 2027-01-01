Feature: Hung jobs are bounded and dead jobs are reaped on startup

  Scenario: A job whose process is already dead fails as soon as the runner starts again
    Given a runner that was killed while a local job was running
    And the process of that job has died
    When the runner is started again
    Then the job is failed well before its lease expires

  Scenario: A silent job is terminated by the hang guard and working jobs finish
    Given a runner with a hang guard of two seconds
    When it runs a silent job, a job that keeps writing past the guard and a short job
    Then the silent job is failed and its processes are gone
    And the other two jobs are finished

  Scenario: Shutdown force-stops a job that ignores the stop signal
    Given a runner with a running job that ignores the stop signal
    When the runner is told to stop
    Then the runner exits cleanly within the drain bound
    And the ignoring job is failed and its processes are gone
