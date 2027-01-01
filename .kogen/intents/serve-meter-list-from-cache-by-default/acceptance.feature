Feature: Serve meter list from cache by default

  Scenario: Plain meter list shows the stored reading without running any meter source
    Given a cached-meter seat "seat" with a meter source reporting 40% remaining
    And a cached-meter stored reading for "seat" at 70% taken 30 seconds ago
    When the cached-meter list is run with ""
    Then no cached-meter source was run
    And the cached-meter line for "seat" shows "remaining=0.70"
    And the cached-meter line for "seat" shows "age="
    And the cached-meter line for "seat" does not show "stale"
    And the cached-meter line for "seat" does not show "last_error"

  Scenario: A stale reading and a failed background refresh are shown with the last known values
    Given a cached-meter seat "seat" with a meter source reporting 70% remaining
    And the cached-meter service has stored the reading for "seat"
    And the cached-meter source for "seat" starts failing
    And the cached-meter service has recorded the failure
    And the cached-meter stored readings are aged by 3600 seconds
    When the cached-meter list is run with ""
    Then no cached-meter source was run
    And the cached-meter line for "seat" shows "remaining=0.70"
    And the cached-meter line for "seat" shows "stale"
    And the cached-meter line for "seat" shows "last_error="
    And the cached-meter line for "seat" shows "seat-meter-broke"
    Given the cached-meter source for "seat" recovers reporting 60% remaining
    When the cached-meter list is run with "--refresh"
    Then the cached-meter line for "seat" shows "remaining=0.60"
    And the cached-meter line for "seat" does not show "last_error"

  Scenario: Refresh reads live, updates the stored readings and prints them
    Given a cached-meter seat "first" with a meter source reporting 40% remaining
    And a cached-meter seat "second" with a meter source reporting 55% remaining
    And a cached-meter stored reading for "first" at 70% taken 3600 seconds ago
    When the cached-meter list is run with "--refresh"
    Then the cached-meter source for "first" was run
    And the cached-meter source for "second" was run
    And the cached-meter line for "first" shows "remaining=0.40"
    And the cached-meter line for "second" shows "remaining=0.55"
    Given the cached-meter run markers are cleared
    When the cached-meter list is run with ""
    Then no cached-meter source was run
    And the cached-meter line for "first" shows "remaining=0.40"
    And the cached-meter line for "second" shows "remaining=0.55"

  Scenario: JSON output carries cached and refreshed readings with staleness and error state
    Given a cached-meter seat "seat" with a meter source reporting 40% remaining
    And a cached-meter stored reading for "seat" at 70% taken 3600 seconds ago
    When the cached-meter list is run with "--json"
    Then no cached-meter source was run
    And the cached-meter JSON for "seat" has remaining 70%, stale "true" and no error
    Given the cached-meter source for "seat" starts failing
    When the cached-meter list is run with "--refresh --json"
    Then the cached-meter JSON for "seat" has remaining 70%, stale "true" and error "seat-meter-broke"
    Given the cached-meter source for "seat" recovers reporting 40% remaining
    When the cached-meter list is run with "--refresh --json"
    Then the cached-meter JSON for "seat" has remaining 40%, stale "false" and no error
