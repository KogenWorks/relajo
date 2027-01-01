# model: none — a read chooses cache or live probe per call; no state, order or concurrency is added
Feature: Serve cached fleet in relajo_fleet MCP

  Scenario: relajo_fleet with no arguments returns cached state without SSH
    Given an MCP fleet whose remote host was last probed with 3 ollama slots
    And the MCP fleet remote host now has 5 ollama slots
    When an agent calls relajo_fleet with no arguments
    Then the MCP fleet call did not invoke SSH
    And the MCP fleet text shows the remote host with 3 ollama slots

  Scenario: relajo_fleet with refresh true probes live
    Given an MCP fleet whose remote host was last probed with 3 ollama slots
    And the MCP fleet remote host now has 5 ollama slots
    When an agent calls relajo_fleet with refresh true
    Then the MCP fleet call invoked SSH
    And the MCP fleet text shows the remote host with 5 ollama slots
