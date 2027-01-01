# model: none — read-only bounded query optimization with no new state transitions or concurrency

Feature: Speed up sessions list query

  Scenario: Listing sessions queries only the bounded result set from indexed columns
    Given a catalog with 13000 sessions created through rel
    When I list sessions with the default limit
    Then the list output returns 20 session rows and indicates 13000 total sessions
    And the catalog database indexes both created-at and last-seen ordering without a temporary sort

  Scenario: Output remains identical for active and recent sessions
    Given a catalog with older sessions, recent sessions, and tied last-seen timestamps
    When I call relajo_sessions with limit 5
    Then relajo_sessions returns the 5 most recently active sessions with stable tie-breaking
    When I list sessions with limit 5 and json output
    Then the json list returns the first 5 sessions in creation order
