# model: none — a single read path with an opt-in refresh flag, no ordering or concurrency requirements
Feature: Skip SSH alias refresh on sessions list

  Scenario: Listing sessions shows cached aliases without opening an SSH connection
    Given a cached-alias workstation whose remote "farbox" has no route back
    And the cached-alias workstation has a session aliased "manager"
    When the cached-alias workstation lists sessions with the CLI, by parent "manager", and with relajo_sessions
    Then the CLI list and relajo_sessions show the alias "manager"
    And the cached-alias workstation opened no SSH connection

  Scenario: Passing --refresh to the CLI list fetches remote aliases
    Given a cached-alias workstation whose remote "farbox" has no route back
    And "farbox" has a session aliased "outreach" for the cached-alias workstation
    When the cached-alias workstation runs sessions list
    Then the listing does not show the alias "outreach"
    And the cached-alias workstation opened no SSH connection
    When the cached-alias workstation runs sessions list with --refresh
    Then the listing shows the alias "outreach"
    And the cached-alias workstation contacted "farbox"
    When the cached-alias workstation runs sessions list
    Then the listing shows the alias "outreach"

  Scenario: Asking relajo_sessions to refresh fetches remote aliases
    Given a cached-alias workstation whose remote "farbox" has no route back
    And "farbox" has a session aliased "outreach" for the cached-alias workstation
    When the cached-alias workstation calls relajo_sessions
    Then the listing does not show the alias "outreach"
    And the cached-alias workstation opened no SSH connection
    When the cached-alias workstation calls relajo_sessions with refresh
    Then the listing shows the alias "outreach"
    And the cached-alias workstation contacted "farbox"
