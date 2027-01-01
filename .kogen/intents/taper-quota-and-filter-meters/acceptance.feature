# model: none — tapered reserve calculation and meter reading filtering are pure functions of configuration, stored readings and current time with no state or concurrency of their own
Feature: Taper quota reserve and filter stale meters

  Scenario Outline: An account near weekly reset dispatches down to the tapered floor
    Given a single tapered-quota claude account "solo"
    And tapered-quota reading for "solo" has <remaining>% weekly remaining, resetting in 3.3 hours, read 0 minutes ago
    When a tapered-quota claude job is dispatched by the service
    Then the tapered-quota job is <outcome>

    Examples:
      | remaining | outcome            |
      | 23.5      | finished on "solo" |
      | 10.0      | finished on "solo" |
      | 5.0       | finished on "solo" |
      | 4.4       | queued             |

  Scenario Outline: An account far from weekly reset enforces the full 20 percent reserve
    Given a single tapered-quota claude account "solo"
    And tapered-quota reading for "solo" has <remaining>% weekly remaining, resetting in 74 hours, read 0 minutes ago
    When a tapered-quota claude job is dispatched by the service
    Then the tapered-quota job is <outcome>

    Examples:
      | remaining | outcome            |
      | 23.5      | finished on "solo" |
      | 19.9      | queued             |

  Scenario: Disabled and unconfigured accounts are excluded from account selection
    Given tapered-quota claude accounts "disabled_seat" (disabled) and "active_seat" (enabled)
    And tapered-quota reading for "disabled_seat" has 95% weekly remaining, resetting in 2 hours, read 0 minutes ago
    And tapered-quota reading for "ghost_seat" has 99% weekly remaining, resetting in 1 hours, read 0 minutes ago
    And tapered-quota reading for "active_seat" has 60% weekly remaining, resetting in 48 hours, read 0 minutes ago
    When a tapered-quota claude job is dispatched by the service
    Then the tapered-quota job is finished on "active_seat"

  Scenario Outline: Expired, unset-reset, and stale readings are excluded from account selection
    Given a single tapered-quota claude account "solo"
    And tapered-quota reading for "solo" has <remaining>% weekly remaining, <reset>, read <age> minutes ago
    When a tapered-quota claude job is dispatched by the service
    Then the tapered-quota job is <outcome>

    Examples:
      | remaining | reset                 | age | outcome            |
      | 5         | expired 1 minute ago  | 0   | finished on "solo" |
      | 5         | with no reset set     | 0   | finished on "solo" |
      | 5         | resetting in 12 hours | 11  | finished on "solo" |
      | 5         | resetting in 12 hours | 0   | queued             |
