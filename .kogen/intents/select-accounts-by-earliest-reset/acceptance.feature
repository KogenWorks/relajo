# model: none — account selection is a pure function of configuration, stored readings and the current time; it keeps no state and has no concurrency of its own
# Unchanged behaviour, quoted from the request: "Surface the selected account and reason in meter/fleet inspection output and dispatch logs, while keeping single-account behavior and all existing commands unchanged."
# Unchanged behaviour, quoted from the request: "Synthetic Build-host check verifies single-account configs and existing dispatch/meter commands behave unchanged."
Feature: Select multi-seat accounts by earliest reset

  Scenario: The account whose weekly window resets soonest wins over preference order and drains below the default floor
    Given two claude seats preferred as "fresh" then "expiring"
    And seat "fresh" has 99% short-window and 100% weekly remaining, resetting weekly in 144 hours
    And seat "expiring" has 85% short-window and 16% weekly remaining, resetting weekly in 8 hours
    When a queued claude job is dispatched by the service
    Then the job ran on seat "expiring"

  Scenario Outline: Selection fails over when the soonest-resetting seat is exhausted
    Given two claude seats preferred as "fresh" then "expiring"
    And seat "fresh" has 99% short-window and 100% weekly remaining, resetting weekly in 144 hours
    And seat "expiring" has <short>% short-window and <weekly>% weekly remaining, resetting weekly in 8 hours
    When a queued claude job is dispatched by the service
    Then the job ran on seat "<seat>"

    Examples:
      | short | weekly | seat     |
      | 19    | 16     | fresh    |
      | 85    | 2      | fresh    |
      | 85    | 3      | expiring |

  Scenario: Selection follows the readings and ties or missing timestamps keep preference order
    Given two claude seats preferred as "first" then "second"
    And seat "first" has 90% short-window and 60% weekly remaining, resetting weekly in 48 hours
    And seat "second" has 90% short-window and 60% weekly remaining, resetting weekly in 96 hours
    When a queued claude job is dispatched by the service
    Then the job ran on seat "first"
    When seat "second" now resets weekly in 30 hours
    And a queued claude job is dispatched by the service
    Then the job ran on seat "second"
    When both seats now reset weekly at the same moment
    And a queued claude job is dispatched by the service
    Then the job ran on seat "first"
    When both seats now have no reset timestamp
    And a queued claude job is dispatched by the service
    Then the job ran on seat "first"

  Scenario Outline: The selected seat and reason are surfaced in inspection output and dispatch logs
    Given two claude seats preferred as "first" then "second"
    And seat "first" has 90% short-window and 60% weekly remaining, <first reset>
    And seat "second" has 90% short-window and 60% weekly remaining, <second reset>
    When a queued claude job is dispatched by the service
    Then the job ran on seat "<seat>"
    And the dispatch log names seat "<seat>" with reason "<reason>"
    And the meter list names seat "<seat>" as selected with reason "<reason>"
    And the fleet snapshot names seat "<seat>" as selected with reason "<reason>"

    Examples:
      | first reset                  | second reset                 | seat   | reason                             |
      | resetting weekly in 96 hours | resetting weekly in 48 hours | second | earliest weekly reset              |
      | resetting weekly in 48 hours | resetting weekly in 48 hours | first  | tie-break by preference order      |
      | with no weekly reset         | with no weekly reset         | first  | fallback on missing reset timestamp |

  Scenario: A single account keeps the configured floor and its previous output
    Given a single claude seat "solo"
    And seat "solo" has 85% short-window and 16% weekly remaining, resetting weekly in 8 hours
    When a queued claude job is dispatched by the service
    Then the job waits below min_remaining 0.20
    And no inspection output mentions a selected seat
    When seat "solo" has 85% short-window and 50% weekly remaining, resetting weekly in 8 hours
    And the service runs until the waiting job ends
    Then the job ran on seat "solo"
    And the dispatch log has no selection reason
    And no inspection output mentions a selected seat
