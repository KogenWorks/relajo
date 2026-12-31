# Unchanged behaviour quoted from the request:
# "Keep all existing spawn, status, wait, sessions, message, and stop behaviors unchanged, and keep human-facing visual UIs out of Relajo."
# model: none — the fleet snapshot is read-only and adds no state, ordering or concurrency rules
Feature: Live fleet topology and capacity

  Scenario: The fleet command shows hosts, slots, tiers, meters and the orchestration tree
    Given a fleet with a remote host, seeded meters and a running and a queued worker
    When I run the fleet command as text and as JSON Lines
    Then both outputs show the hosts, slot counts, tier meters and the parent-to-child tree with the wait reason

  Scenario: An unreachable remote host does not hide local state
    Given a fleet with a remote host, seeded meters and a running and a queued worker
    And the fleet remote host refuses ssh
    When I run the fleet command as text and as JSON Lines
    Then the remote host is reported unreachable and the local state is still shown

  Scenario: The fleet tool returns a compact summary and the guidance names it
    Given a fleet with a remote host, seeded meters and a running and a queued worker
    When an agent initializes the tool server and calls the fleet tool
    Then the summary covers hosts, capabilities, tiers, meters and the tree and the guidance names the tool

  Scenario: Hosts and capabilities can be listed
    Given a fleet with a remote host, seeded meters and a running and a queued worker
    Then the host list and capability list show the fleet as text and as JSON Lines

  Scenario: Spawn, status, wait, sessions, message and stop behave as before
    Given a fleet with a remote host, seeded meters and a running and a queued worker
    Then the worker commands and tools still report, message, stop and wait for the workers
