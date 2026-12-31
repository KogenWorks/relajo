Feature: Wait for workers and batch status cleanly

  # model: model.qnt covers the job wait return conditions

  Background:
    Given a waiting machine with stub workers

  Scenario: One status call reports several jobs or all active and recent jobs
    When the coordinator spawns a finishing worker and a held worker
    Then a status call with both ids reports each status and the finished answer
    And a status call without an id lists the active and the recent job

  Scenario: Waiting for all, waiting for any and an explicit timeout
    When the coordinator spawns two held workers
    Then waiting with an explicit timeout returns a partial progress summary
    And waiting for any returns once the first worker is released
    And waiting for all returns once the second worker is released

  Scenario: The default timeout is the caller's provider cache window minus one minute
    Given the caller has a two minute provider cache window
    When the coordinator spawns two held workers
    Then waiting without a timeout gives up after one minute with partial progress

  Scenario: Results hold the clean final answer
    Then a claude worker answer longer than 4 KB is stored whole without event envelopes
    And a codex worker stores only its last message
    And a worker without structured output keeps its plain output

  Scenario: The tool server guides delegation and waiting
    Then the initialization instructions and the spawn tool recommend background waiting and batch status
