Feature: Make fleet and MCP fleet under 15 ms and 5 ms

  This feature keeps the fleet view fast on a recorded history. Timings are medians of 21 calls on the local host.

  Scenario: The fleet command answers in under 15 ms
    Given fast-fleet-narrow-rows-and-probe-cache: a history of 2000 old sessions and 500 finished jobs
    When fast-fleet-narrow-rows-and-probe-cache: I time rel fleet
    Then fast-fleet-narrow-rows-and-probe-cache: the timed output shows the active work
    And fast-fleet-narrow-rows-and-probe-cache: the median call takes less than 15 ms

  Scenario: The fleet tool answers in under 5 ms
    Given fast-fleet-narrow-rows-and-probe-cache: a history of 2000 old sessions and 500 finished jobs
    When fast-fleet-narrow-rows-and-probe-cache: I time relajo_fleet on one MCP server
    Then fast-fleet-narrow-rows-and-probe-cache: the timed output shows the active work
    And fast-fleet-narrow-rows-and-probe-cache: the median call takes less than 5 ms

  Scenario: Store statements do not grow with the job history
    Given fast-fleet-narrow-rows-and-probe-cache: a history of 20 old sessions and 10 finished jobs
    And fast-fleet-narrow-rows-and-probe-cache: a second history of 20 old sessions and 100 finished jobs
    When fast-fleet-narrow-rows-and-probe-cache: I count the store statements of one fleet snapshot of each history
    Then fast-fleet-narrow-rows-and-probe-cache: each snapshot shows the active work
    And fast-fleet-narrow-rows-and-probe-cache: each snapshot runs at most 20 statements

  Scenario: A resource reading is reused for a short time
    Given fast-fleet-narrow-rows-and-probe-cache: probe tools that report 1000 free pages
    When fast-fleet-narrow-rows-and-probe-cache: I read the local host from rel fleet
    Then fast-fleet-narrow-rows-and-probe-cache: the local host has 4096000 free memory bytes
    When fast-fleet-narrow-rows-and-probe-cache: the probe tools report 2000 free pages
    And fast-fleet-narrow-rows-and-probe-cache: I read the local host from rel fleet
    Then fast-fleet-narrow-rows-and-probe-cache: the local host has 4096000 free memory bytes
    When fast-fleet-narrow-rows-and-probe-cache: 15 seconds pass
    And fast-fleet-narrow-rows-and-probe-cache: I read the local host from rel fleet
    Then fast-fleet-narrow-rows-and-probe-cache: the local host has 8192000 free memory bytes

  Scenario: The resource probe tools run at the same time
    Given fast-fleet-narrow-rows-and-probe-cache: probe tools that report 1000 free pages
    And fast-fleet-narrow-rows-and-probe-cache: each probe tool takes 500 ms
    When fast-fleet-narrow-rows-and-probe-cache: I read the local host from rel fleet
    Then fast-fleet-narrow-rows-and-probe-cache: the local host has 4096000 free memory bytes
    And fast-fleet-narrow-rows-and-probe-cache: that read takes less than 1200 ms
