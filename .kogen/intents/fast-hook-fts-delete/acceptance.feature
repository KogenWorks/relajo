Feature: Fast hooks on large session databases

  Scenario: Hooks keep one search row per session and stay fast
    Given fast-hook-fts-delete: a database of 20000 indexed sessions
    When fast-hook-fts-delete: hooks write the sessions "hook-session" and "!!" from "/work/first" and then from "/work/second"
    Then fast-hook-fts-delete: the session "hook-session" has exactly one search row, with directory "/work/second"
    And fast-hook-fts-delete: the session "!!" has exactly one search row, with directory "/work/second"
    And fast-hook-fts-delete: another hook from "/work/second" leaves the search row of "hook-session" in place
    And fast-hook-fts-delete: a second search row of "hook-session" is gone after its next hook from "/work/second"
    And fast-hook-fts-delete: a pre-tool-use hook for the unchanged session takes less than 10 ms
    And fast-hook-fts-delete: a pre-tool-use hook for the changed session takes less than 10 ms
    And fast-hook-fts-delete: a pre-tool-use hook for the new session takes less than 10 ms
    And fast-hook-fts-delete: a post-tool-use hook for the changed session takes less than 10 ms

  Scenario: Overlapping writes keep one search row per session
    Given fast-hook-fts-delete: a database of 100 indexed sessions
    Then fast-hook-fts-delete: overlapping writes of the session "hook-session" leave exactly one search row
    And fast-hook-fts-delete: overlapping writes of the session "!!" leave exactly one search row
