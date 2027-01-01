# model: none — raising a single subprocess deadline constant has no state transitions, ordering or concurrency protocol of its own
Feature: Raise agy usage meter timeout above 10s spikes

  Scenario: A 12-second agy usage probe completes and records the updated reading
    Given an agy meter timeout test account
    And the fake agy usage command waits 12 seconds before reporting 73% weekly remaining for "Gemini Models"
    When I refresh the meter listing for the agy meter timeout account
    Then the agy meter reading records 73% weekly remaining for "Gemini Models" without a killed error

  Scenario: A hung agy usage process is terminated when the raised timeout expires
    Given an agy meter timeout test account
    And the fake agy usage command hangs indefinitely while recording its process id
    When I refresh the meter listing for the agy meter timeout account
    Then the agy meter probe fails with a killed error and the hung process is gone
