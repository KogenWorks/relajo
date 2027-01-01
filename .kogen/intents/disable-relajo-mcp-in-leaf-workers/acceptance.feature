Feature: Leaf workers do not load the Relajo MCP server by default

  This feature keeps the Relajo MCP server out of spawned leaf workers unless a launch asks for it.

  Scenario Outline: A worker started from the shell does not load Relajo MCP by default
    Given disable-relajo-mcp-in-leaf-workers: a machine with stand-in harnesses
    When disable-relajo-mcp-in-leaf-workers: a "<harness>" worker is started from the shell without asking for Relajo MCP
    Then disable-relajo-mcp-in-leaf-workers: the "<harness>" worker does not load Relajo MCP

    Examples:
      | harness |
      | codex   |
      | agy     |

  Scenario Outline: A worker started from the shell loads Relajo MCP when asked
    Given disable-relajo-mcp-in-leaf-workers: a machine with stand-in harnesses
    When disable-relajo-mcp-in-leaf-workers: a "<harness>" worker is started from the shell asking for Relajo MCP
    Then disable-relajo-mcp-in-leaf-workers: the "<harness>" worker loads Relajo MCP

    Examples:
      | harness |
      | claude  |
      | codex   |
      | agy     |

  Scenario Outline: A spawned worker does not load Relajo MCP by default
    Given disable-relajo-mcp-in-leaf-workers: a machine with stand-in harnesses
    When disable-relajo-mcp-in-leaf-workers: relajo_spawn starts a "<harness>" worker on a "<kind>" tier without asking for Relajo MCP
    Then disable-relajo-mcp-in-leaf-workers: the "<harness>" worker does not load Relajo MCP

    Examples:
      | harness | kind   |
      | codex   | single |
      | agy     | pool   |

  Scenario Outline: A spawned worker loads Relajo MCP when relajo_spawn asks
    Given disable-relajo-mcp-in-leaf-workers: a machine with stand-in harnesses
    When disable-relajo-mcp-in-leaf-workers: relajo_spawn starts a "<harness>" worker on a "<kind>" tier asking for Relajo MCP
    Then disable-relajo-mcp-in-leaf-workers: the "<harness>" worker loads Relajo MCP

    Examples:
      | harness | kind   |
      | claude  | single |
      | codex   | pool   |
      | agy     | single |
