Feature: Keep rel serve alive on SQLite lock

  Scenario: Concurrent background jobs finishing simultaneously persist all results without SQLITE_BUSY errors
    Given a running rel serve daemon with capacity for 6 concurrent workers
    And 6 queued jobs with distinct exit codes waiting on a shared release gate
    When all 6 jobs are started and released simultaneously
    Then every job persists its expected status, exit code, and output
    And the rel serve stderr contains no SQLITE_BUSY or database is locked errors

  Scenario: rel serve remains running with zero restarts and zero reaped jobs under concurrent completions
    Given a running rel serve daemon with capacity for 6 concurrent workers
    And 6 queued jobs with distinct exit codes waiting on a shared release gate
    When all 6 jobs are started and released simultaneously
    Then the original rel serve process remains running with zero restarts
    And the rel serve stderr reports zero reaped jobs

  Scenario: rel serve survives a SQLite write lock held longer than busy_timeout and finishes queued work
    Given a running rel serve daemon with capacity for 1 concurrent worker
    When an external process holds a SQLite write lock past busy_timeout while a job is queued
    Then the original rel serve process remains running with zero restarts
    And once the lock is released the queued job finishes with its expected exit code and output
