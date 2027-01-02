Feature: Drop the leftover sessions stats covering index

  Scenario: Migrating an older database leaves only the active stats index
    Given drop-leftover-sessions-stats-covering-index: a database at schema version 6 holding the leftover index "idx_sessions_stats_covering"
    When drop-leftover-sessions-stats-covering-index: rel opens the database
    Then drop-leftover-sessions-stats-covering-index: the only stats index on sessions is "idx_sessions_stats"
