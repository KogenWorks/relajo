# model: none — scanning and search have no state machine, ordering or concurrency requirement
Feature: Index all harness sessions and search pointers

  Scenario: Scanning indexes sessions for every installed harness
    Given a home directory with claude, codex and agy transcripts
    When I scan that home for sessions
    Then listing sessions shows every seeded session under its harness

  Scenario: Searching for a stored pointer returns its session
    Given a home directory with a claude transcript mentioning commit f04953a7
    When I scan that home for sessions
    Then inspecting the session shows the pointer "commit:f04953a7"
    And searching for "f04953a7" returns that session
