Feature: Reload MCP config and warn on stale binary
  # model: none — per-call mtime stat check on config file and binary path guarded by a mutex; no multi-step protocol or workflow state machine
  # When neither the configuration file nor the binary has changed, tool behavior and output remain unchanged.

  Scenario: Editing the configuration file while rel mcp is running takes effect on the next relajo_spawn call
    Given a running rel mcp server with an initial config and binary
    When I add a new tier to the config file while rel mcp is running
    And I call relajo_spawn with that new tier without restarting rel mcp
    Then relajo_spawn queues a job using the newly added tier without a binary warning

  Scenario: Replacing the rel executable on disk while rel mcp is running appends a one-line restart notice
    Given a running rel mcp server with an initial config and binary
    When I replace the rel executable on disk with a newer copy while rel mcp is running
    And I call relajo_sessions without restarting rel mcp
    Then the response includes a one-line notice that the binary was updated and a restart is needed

  Scenario: Unchanged config and binary preserve tool behavior and output
    Given a running rel mcp server with an initial config and binary
    When I call relajo_sessions without modifying the config or binary
    Then the response matches the unchanged output with no binary warning
