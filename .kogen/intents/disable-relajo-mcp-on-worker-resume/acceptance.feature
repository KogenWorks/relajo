# model: none — the change only selects command-line flags for a resumed session from its stored record; there is no new state machine, ordering or concurrency.
Feature: Relajo MCP on resumed leaf workers

  Scenario Outline: a leaf worker resumed from the shell does not load Relajo MCP
    Given resume-mcp: a "<harness>" leaf worker started without asking for Relajo MCP
    When resume-mcp: the session is resumed headlessly from the shell
    Then resume-mcp: the resumed "<harness>" does not load Relajo MCP

    Examples:
      | harness |
      | claude  |
      | codex   |
      | agy     |

  Scenario Outline: a leaf worker resumed by an incoming message does not load Relajo MCP
    Given resume-mcp: a "<harness>" leaf worker started without asking for Relajo MCP
    When resume-mcp: a message arrives that wakes the session
    Then resume-mcp: the resumed "<harness>" does not load Relajo MCP

    Examples:
      | harness |
      | claude  |
      | codex   |
      | agy     |

  Scenario Outline: a leaf worker that opted in keeps Relajo MCP when resumed
    Given resume-mcp: a "<harness>" leaf worker started asking for Relajo MCP
    When resume-mcp: the session is resumed headlessly from the shell
    Then resume-mcp: the resumed "<harness>" keeps its MCP setup

    Examples:
      | harness |
      | claude  |
      | codex   |
      | agy     |

  Scenario Outline: an interactive orchestrator resumed headlessly keeps Relajo MCP
    Given resume-mcp: an interactive "<harness>" orchestrator session
    When resume-mcp: the session is resumed headlessly from the shell
    Then resume-mcp: the resumed "<harness>" keeps its MCP setup

    Examples:
      | harness |
      | claude  |
      | codex   |
      | agy     |

  Scenario Outline: an interactive orchestrator resumed interactively keeps Relajo MCP
    Given resume-mcp: an interactive "<harness>" orchestrator session
    When resume-mcp: the session is resumed interactively
    Then resume-mcp: the resumed "<harness>" keeps its MCP setup

    Examples:
      | harness |
      | claude  |
      | codex   |
      | agy     |
