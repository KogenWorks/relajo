# Unchanged behaviour quoted from the request:
# "Keep host/capability/tier/meter reporting, remote host aggregation, unreachable-host handling, and text/JSONL output formats unchanged."
# model: none — the fleet snapshot is a read-only view and adds no state, ordering between operations or concurrency rules
Feature: Fast and newest-first fleet snapshot

  Scenario: Thousands of recently imported historical sessions are left out without reading their transcripts
    Given a catalog of 3000 recently imported but long inactive sessions with transcripts
    And recently active sessions and jobs of different ages
    When I take the fleet snapshot with the command and with the tool
    Then each snapshot finishes rapidly
    And no snapshot shows a stale historical session
    And every snapshot shows the active and recent work newest first

  Scenario: Hosts, tiers, meters, nesting and output formats stay the same
    Given a fleet with a reachable host, an unreachable host, a seeded meter and nested work
    When I take the fleet snapshot with the command and with the tool
    Then every snapshot reports hosts, capabilities, tiers, meters and nesting in the same formats
