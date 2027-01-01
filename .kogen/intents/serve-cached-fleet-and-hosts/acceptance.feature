# model: none — stateless CLI flag selecting cached SQLite read vs live SSH probe

Feature: Serve cached fleet and host reads

  Scenario: Fleet, host list, and capability list return cached state without opening SSH connections
    Given a cached-fleet remote host "farbox" with capability "ollama" limit 3
    And a cached-fleet snapshot for "farbox" has been stored
    When I run cached-fleet read commands without refresh
    Then no cached-fleet SSH connection was opened
    And all cached-fleet read outputs include "farbox" and "ollama"

  Scenario: Passing --refresh performs a live probe
    Given a cached-fleet remote host "farbox" with capability "ollama" limit 3
    When I run cached-fleet "fleet" with "--refresh"
    Then a cached-fleet SSH connection was opened
    And the cached-fleet output shows "farbox remote reachable"
    When I run cached-fleet "host list" with "--refresh"
    Then a cached-fleet SSH connection was opened
    And the cached-fleet output shows "reachable=true"
    When I run cached-fleet "capability list" with "--refresh"
    Then a cached-fleet SSH connection was opened
    And the cached-fleet output shows "used=0 max=3"
