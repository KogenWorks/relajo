Feature: Interactive session defaults and quickstart

  Scenario: Opening without a mode starts an orchestrator session
    Given interactive-session-open-defaults: a machine with stub harness binaries
    When interactive-session-open-defaults: the user opens a "claude" session without a mode
    Then interactive-session-open-defaults: the stub "claude" harness ran interactively as "orchestrator"
    And interactive-session-open-defaults: a preview without a mode for "codex" is an orchestrator with subagents disabled
    And interactive-session-open-defaults: an explicit direct preview for "codex" stays direct

  Scenario: Starting without a prompt points to the open command
    Given interactive-session-open-defaults: a machine with stub harness binaries
    When interactive-session-open-defaults: the user starts a "claude" session without a prompt
    Then interactive-session-open-defaults: it fails pointing to "rel sessions open claude"
    And interactive-session-open-defaults: no harness ran

  Scenario: The quickstart help shows how to open an interactive session
    Given interactive-session-open-defaults: a machine with stub harness binaries
    When interactive-session-open-defaults: the user reads the top-level help
    Then interactive-session-open-defaults: the quickstart section shows "rel sessions open"
