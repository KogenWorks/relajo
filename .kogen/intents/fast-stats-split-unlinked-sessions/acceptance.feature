Feature: Aggregate unlinked sessions in rel stats without joining jobs

  # "rel stats produces identical totals across all filters (no filter, tiers, harness, since)."
  # model: none — read-only aggregation with no state, order or concurrency
  # The last scenario stores a job with an empty id: a report that joins unlinked sessions to jobs takes its tier.
  # The 25 ms figure depends on the host and its load, so no scenario asserts a wall-clock time.

  Scenario: Totals without a filter
    Given a rel history with job-linked and unlinked sessions
    When I ask for split stats with ""
    Then split stats count 5 sessions, 2 jobs and 4 compactions
    And split stats total 1358 input tokens, 35 output tokens and 1.625 dollars
    And split stats break down as:
      | type      | key    | sessions | jobs | input | output | cost  |
      | tier      | fast   | 1        | 1    | 1100  | 25     | 0.75  |
      | tier      | slow   | 1        | 1    | 210   | 7      | 0.375 |
      | tier      | unset  | 3        | 0    | 48    | 3      | 0.5   |
      | harness   | claude | 3        | 0    | 1043  | 8      | 0.75  |
      | harness   | codex  | 2        | 0    | 205   | 7      | 0.125 |
      | namespace | alpha  | 3        | 1    | 1143  | 28     | 1.25  |
      | namespace | beta   | 2        | 1    | 215   | 7      | 0.375 |

  Scenario Outline: Totals for a tier
    Given a rel history with job-linked and unlinked sessions
    When I ask for split stats with "--tier <tier>"
    Then split stats count 1 sessions, 1 jobs and <compactions> compactions
    And split stats total <input> input tokens, <output> output tokens and <cost> dollars
    And split stats break down as:
      | type      | key         | sessions | jobs | input          | output          | cost           |
      | tier      | <tier>      | 1        | 1    | <input>        | <output>        | <cost>         |
      | harness   | <harness>   | 1        | 0    | <sessionInput> | <sessionOutput> | <sessionCost>  |
      | namespace | <namespace> | 1        | 1    | <input>        | <output>        | <cost>         |

    Examples:
      | tier | harness | namespace | compactions | input | output | cost  | sessionInput | sessionOutput | sessionCost |
      | fast | claude  | alpha     | 2           | 1100  | 25     | 0.75  | 1000         | 5             | 0.25        |
      | slow | codex   | beta      | 1           | 210   | 7      | 0.375 | 200          | 7             | 0.125       |

  Scenario: Totals for a harness
    Given a rel history with job-linked and unlinked sessions
    When I ask for split stats with "--harness claude"
    Then split stats count 3 sessions, 0 jobs and 3 compactions
    And split stats total 1043 input tokens, 8 output tokens and 0.75 dollars
    And split stats break down as:
      | type      | key    | sessions | jobs | input | output | cost |
      | tier      | fast   | 1        | 0    | 1000  | 5      | 0.25 |
      | tier      | unset  | 2        | 0    | 43    | 3      | 0.5  |
      | harness   | claude | 3        | 0    | 1043  | 8      | 0.75 |
      | namespace | alpha  | 3        | 0    | 1043  | 8      | 0.75 |

  Scenario: Totals since a point in time
    Given a rel history with job-linked and unlinked sessions
    When I ask for split stats with "--since 2h"
    Then split stats count 3 sessions, 1 jobs and 3 compactions
    And split stats total 1143 input tokens, 28 output tokens and 1.25 dollars
    And split stats break down as:
      | type      | key    | sessions | jobs | input | output | cost |
      | tier      | fast   | 1        | 1    | 1100  | 25     | 0.75 |
      | tier      | unset  | 2        | 0    | 43    | 3      | 0.5  |
      | harness   | claude | 3        | 0    | 1043  | 8      | 0.75 |
      | namespace | alpha  | 3        | 1    | 1143  | 28     | 1.25 |

  Scenario: Unlinked sessions are aggregated without joining the jobs table
    Given a rel history with job-linked and unlinked sessions
    And the history also holds a job with an empty id and tier "ghost"
    When I ask for split stats with "--harness claude"
    Then split stats break down as:
      | type      | key    | sessions | jobs | input | output | cost |
      | tier      | fast   | 1        | 0    | 1000  | 5      | 0.25 |
      | tier      | unset  | 2        | 0    | 43    | 3      | 0.5  |
      | harness   | claude | 3        | 0    | 1043  | 8      | 0.75 |
      | namespace | alpha  | 3        | 0    | 1043  | 8      | 0.75 |
