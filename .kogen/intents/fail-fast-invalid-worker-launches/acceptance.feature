Feature: Fail fast on invalid worker launches and stalls

  # model: model.qnt covers the queued, running and stopped order with a capability limit

  Background:
    Given a fail-fast machine with stub harnesses

  Scenario: An unknown capability is refused and a held job says why it waits
    Then spawning and job add with an unknown capability fail naming the registered ones and queue nothing
    When two jobs are queued on a one slot capability registered without a host while the service runs
    Then the first runs locally and the second reports why it waits

  Scenario: A model carrying an effort suffix is launched without the effort flag
    Then workers on suffixed models are launched without --effort
    And workers on other models are launched with --effort

  Scenario: A stored job result holds no harness warning banner
    Then a finished agy worker result is exactly its answer

  Scenario: The service logs startup, dispatch, waiting and failure
    When the service handles a dispatched, a waiting and a failing job
    Then the service output has a line for each of those events

  Scenario: The stop tool ends running and queued workers
    When one worker is running and another is queued behind it
    Then relajo_stop ends the queued worker and the running worker with its harness process
