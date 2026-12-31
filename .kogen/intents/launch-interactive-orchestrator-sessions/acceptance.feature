# model: none — a launch builds one command and each hook decision depends only on its payload and role
# Unchanged behaviour required by the request: "Synthetic Build-host checks verify existing session start behavior remains unchanged."
Feature: Launch interactive orchestrator sessions cleanly

  Scenario Outline: An interactive launch previews and runs the harness with an explicit role
    Given a launch machine with stub harness binaries
    When the user previews an interactive "<harness>" session in "<mode>" mode
    Then the preview sets the role "<mode>" and native subagents are "<subagents>"
    And previewing did not run any harness
    When the user opens an interactive "<harness>" session in "<mode>" mode
    Then the stub harness ran interactively with role "<mode>" and native subagents "<subagents>"

    Examples:
      | harness | mode         | subagents |
      | claude  | orchestrator | disabled  |
      | claude  | direct       | enabled   |
      | codex   | orchestrator | disabled  |
      | codex   | direct       | enabled   |

  Scenario: The pre-tool hook denies native subagent calls only for orchestrators
    Given a launch machine with stub harness binaries
    When the user opens an interactive "claude" session in "orchestrator" mode
    Then the hooks of that session deny the native subagent tools pointing to "relajo_spawn"
    When the user opens an interactive "claude" session in "direct" mode
    Then the hooks of that session allow the native subagent tools
    And the hooks of that session allow the shell command "git reset --hard"
    And the hooks of that session allow the shell command "codex exec hello"
    And the launch machine lists the hooked session as interactive

  Scenario: The existing session start is unchanged
    Given a launch machine with stub harness binaries
    When the user previews a session start for claude
    Then the preview is the headless worker command
    And previewing did not run any harness
