# model: none — bounding list/search output sizes and truncating inline job results is stateless output formatting with no state machine, ordering, or concurrency protocol

Feature: Bound default list and wait output sizes

  Scenario: Sessions list and find default to at most 20 rows and indicate more matches
    Given a relajo workspace with 25 indexed sessions matching "boundedquery"
    When I run "rel sessions list" without a limit
    Then the output contains 20 session rows and indicates more of 25 sessions exist
    When I run "rel sessions find boundedquery" without a limit
    Then the output contains 20 session rows and indicates more of 25 sessions exist

  Scenario: Job list truncates long results and prints the path to the full output
    Given a relajo workspace with a finished job whose result is 1200 characters long
    When I run "rel job list" without full
    Then the job list output truncates the inline result and prints a readable path containing the full 1200-character result

  Scenario: Job wait and relajo_status bound long results and print the path to the full output
    Given a relajo workspace with a finished job whose result is 1200 characters long
    When I run "rel job wait" on that job without full
    Then the output contains a bounded summary and a readable path containing the full 1200-character result
    When I call MCP tool relajo_status on that job without full
    Then the output contains a bounded summary and a readable path containing the full 1200-character result

  Scenario: Explicit --limit and --full override the default caps
    Given a relajo workspace with 25 indexed sessions matching "boundedquery"
    When I run "rel sessions list --limit 25"
    Then the output contains 25 session rows without a truncation warning
    When I run "rel sessions find boundedquery --full"
    Then the output contains 25 session rows without a truncation warning
    Given a relajo workspace with a finished job whose result is 1200 characters long
    When I run "rel job list --full"
    Then the output contains the full 1200-character result inline
    When I run "rel job wait" on that job with full
    Then the output contains the full 1200-character result inline
