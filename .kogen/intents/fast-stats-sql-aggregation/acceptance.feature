Feature: Aggregate rel stats in SQL

  # "`rel stats` returns identical totals and breakdowns (including time-window and harness filters) using database-side aggregation."
  # model: none — read-only aggregation with no state, order or concurrency
  # Where the aggregation runs cannot be observed through the rel CLI; the scenarios check the unchanged
  # output and the creation-time index that the request asks for.

  Scenario: Totals and breakdowns respect the time window
    Given a rel database holding usage from several tiers, harnesses and namespaces
    When I report stats as jsonl since the start of the window
    Then the stats summary counts 3 sessions, 3 jobs and 2 compactions
    And the stats summary totals 1111 input tokens, 22 output tokens and 0.875 dollars
    And the stats breakdowns are:
      | type      | key    | sessions | jobs | input | output  | cost    |
      | tier      | fast   | 1        | 2    | 1110  | 20      | 0.75    |
      | tier      | unset  | 2        | 1    | 1     | 2       | 0.125   |
      | harness   | claude | 2        | 0    | 1001  | 2       | 0.375   |
      | harness   | codex  | 1        | 0    | omit  | omit    | omit    |
      | namespace | alpha  | 2        | 2    | 1110  | 20      | 0.75    |
      | namespace | beta   | 1        | 1    | 1     | 2       | 0.125   |

  Scenario: The harness filter drops jobs and other harnesses
    Given a rel database holding usage from several tiers, harnesses and namespaces
    When I report stats as jsonl since the start of the window for harness "claude"
    Then the stats summary counts 2 sessions, 0 jobs and 2 compactions
    And the stats summary totals 1001 input tokens, 2 output tokens and 0.375 dollars
    And the stats breakdowns are:
      | type      | key    | sessions | jobs | input | output | cost  |
      | tier      | fast   | 1        | 0    | 1000  | omit   | 0.25  |
      | tier      | unset  | 1        | 0    | 1     | 2      | 0.125 |
      | harness   | claude | 2        | 0    | 1001  | 2      | 0.375 |
      | namespace | alpha  | 1        | 0    | 1000  | omit   | 0.25  |
      | namespace | beta   | 1        | 0    | 1     | 2      | 0.125 |

  Scenario: An existing database gains a creation-time index on jobs
    Given a rel database from the previous release with no creation-time index on jobs
    When I report stats as jsonl since the start of the window
    Then a creation-time window over jobs is searched through an index
