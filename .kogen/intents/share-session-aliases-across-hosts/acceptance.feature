# Request 3: "Existing local alias resolution continues to work when no remote hosts are configured."
Feature: Share session aliases across configured hosts

  Scenario: An alias created on one host is listed and messaged from the other
    Given a workstation and a host "farbox" that are configured as each other's remote
    When "farbox" creates the alias "outreach" for one of its sessions
    Then the workstation lists "outreach" and a message it sends to "outreach" reaches that session
    When the workstation creates the alias "manager" for one of its sessions
    Then "farbox" lists "manager" and a message it sends to "manager" reaches that session

  Scenario: An alias reaches a configured host that has no route back
    Given a workstation that configures "farbox" while "farbox" configures no host
    When the workstation creates the alias "manager" for one of its sessions
    Then "farbox" lists "manager" for that session
    When the workstation moves "manager" to another of its sessions
    Then "farbox" lists "manager" for that session
    When the workstation removes "manager"
    Then "farbox" no longer knows "manager"

  Scenario: Updates and removals on one host are reflected on the other
    Given a workstation and a host "farbox" that are configured as each other's remote
    When "farbox" creates the alias "outreach" for one of its sessions
    Then the workstation lists "outreach" and a message it sends to "outreach" reaches that session
    When "farbox" moves "outreach" to another of its sessions
    Then the workstation lists "outreach" and a message it sends to "outreach" reaches that session
    When "farbox" removes "outreach"
    Then the workstation no longer knows "outreach"

  Scenario: Local aliases work without remote hosts
    Given a workstation with no remote hosts
    When the workstation creates the alias "solo" for one of its sessions
    Then the workstation lists "solo" and a message it sends to "solo" reaches that session
    When the workstation removes "solo"
    Then the workstation no longer knows "solo"
    And no other host was contacted
