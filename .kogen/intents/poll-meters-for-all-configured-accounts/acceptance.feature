# model: none — each poll reads every account independently and stores it with the existing newest-reading-wins write; there is no new ordering or shared state between accounts
# Unchanged behaviour, quoted from the request: "Keep existing harness meter polling, fleet/meter output compatibility, and job dispatch unchanged."
# Unchanged behaviour, quoted from the request: "Synthetic Build-host check verifies existing meter polling and list output for already-supported harnesses remain unchanged."
Feature: Poll proactive meters for all configured accounts

  Scenario Outline: A home source and a meter command are read by the service and by meter list and feed selection
    Given a polled <harness> seat "home-seat" reading its home with 90% short-window and 60% weekly remaining, resetting weekly in 96 hours
    And a polled <harness> seat "command-seat" with a meter command reporting 70% short-window and 50% weekly remaining, resetting weekly in 48 hours
    When the service polls usage and dispatches a <harness> job
    Then the polled job ran on seat "command-seat"
    And the database holds "<short>" at 90% and "<weekly>" at 60% for seat "home-seat"
    And the database holds "<short>" at 70% and "<weekly>" at 50% for seat "command-seat"
    When the stored readings are cleared
    And the meter list is inspected
    Then the meter list shows seat "home-seat" window "<short>" at "0.90" and window "<weekly>" at "0.60"
    And the meter list shows seat "command-seat" window "<short>" at "0.70" and window "<weekly>" at "0.50"
    And the meter list selects seat "command-seat"

    Examples:
      | harness | short     | weekly    |
      | claude  | five_hour | seven_day |
      | codex   | 5h        | weekly    |

  Scenario Outline: A broken meter source does not stop the healthy account
    Given a polled claude seat "broken-seat" with the meter command "<command>"
    And a polled claude seat "healthy-seat" with a meter command reporting 70% short-window and 50% weekly remaining, resetting weekly in 48 hours
    When the service polls usage and dispatches a claude job
    Then the polled job ran on seat "healthy-seat"
    And the database holds "five_hour" at 70% and "seven_day" at 50% for seat "healthy-seat"
    When the meter list is inspected
    Then the meter list shows seat "healthy-seat" window "five_hour" at "0.70" and window "seven_day" at "0.50"
    And the meter list shows seat "broken-seat" as unknown
    And the meter list selects seat "healthy-seat"

    Examples:
      | command                  |
      | exit 3                   |
      | /nonexistent/seat-meter  |
      | echo not-json            |

  Scenario: Codex and agy polling and list output stay as they were
    Given a polled codex seat "codex-seat" reading its home with 90% short-window and 60% weekly remaining, resetting weekly in 96 hours
    And the agy command reports 75% weekly remaining for Gemini models
    When the service polls usage and dispatches a codex job
    Then the polled job ran on seat "codex-seat"
    When the meter list is inspected
    Then the meter list shows seat "codex-seat" window "5h" at "0.90" and window "weekly" at "0.60"
    And the meter list has a line for "agy" containing 'harness=agy group="Gemini Models" window=weekly remaining=0.75'
    And the meter list has a line for "claude" containing "harness=claude remaining=unknown reset=unknown age=unknown"
    And the meter list ends with "0 errors, 0 warnings, 4 notes"
