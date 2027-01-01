# model: none — stateless CLI output bounding with no state, order, or concurrency changes
Feature: Bound fleet command output

  Scenario: rel fleet and rel fleet --jsonl default to compact bounded output
    Given a fleet database with 150 active jobs, 60 ended jobs, and 200 historical sessions
    When I run rel fleet and rel fleet --jsonl without --full
    Then both outputs are strictly under 16384 bytes
    And both outputs indicate that nodes were omitted

  Scenario: Passing --full returns the complete fleet output
    Given a fleet database with 150 active jobs, 60 ended jobs, and 200 historical sessions
    When I run rel fleet --full and rel fleet --jsonl --full
    Then both outputs contain all 410 seeded nodes
    And neither output indicates truncation
