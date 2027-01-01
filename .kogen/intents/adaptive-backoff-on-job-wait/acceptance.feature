Feature: Eliminate 50 ms wait polling delay

  # model: none — only the delay between completion checks changes; job states and their ordering are unchanged

  Background:
    Given a local job wait environment

  Scenario: Waiting for a fast local job detects completion within a few milliseconds
    When fast local jobs finish just after a wait on each of them starts
    Then the median time from job completion to the wait result is under 20 milliseconds

  Scenario: An idle wait backs off instead of busy-looping
    When a wait on a job that never finishes runs for 3 seconds
    Then the wait times out having used less than 500 milliseconds of CPU time
