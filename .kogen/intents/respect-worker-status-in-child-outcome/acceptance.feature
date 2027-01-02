Feature: Worker status decides the child outcome

  Scenario Outline: A one-prompt worker that reports it did not finish is reported with that outcome
    Given respect-worker-status-in-child-outcome: a one-prompt child job with check command <check> whose final output reports status <status>
    When respect-worker-status-in-child-outcome: the job runs to its end
    Then respect-worker-status-in-child-outcome: the parent has exactly one child_summary with outcome <status>

    Examples:
      | check | status  |
      | true  | blocked |
      | false | partial |

  Scenario: Only the status line of the final output decides
    Given respect-worker-status-in-child-outcome: exited child sessions with these answers
      | child      | earlier answer          | final answer                                                           | outcome      |
      | blocked-1  | made commit 1a2b3c4d5e  | status: blocked\nsummary: waiting for access                           | blocked      |
      | partial-1  | made commit 1a2b3c4d5e  | status: partial\nsummary: half of the catalog is done                  | partial      |
      | resolved-1 | status: blocked         | status: done\nsummary: made commit 1a2b3c4d5e                          | accomplished |
      | mention-1  | started on the parser   | status: done\nsummary: commit 1a2b3c4d5e now parses status: blocked    | accomplished |
      | mention-2  | started on the parser   | made commit 1a2b3c4d5e, which parses status: partial                   | accomplished |
    When respect-worker-status-in-child-outcome: each child is summarized
    Then respect-worker-status-in-child-outcome: each child has the outcome in the table
