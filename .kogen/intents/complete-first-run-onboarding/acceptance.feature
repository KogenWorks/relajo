Feature: Complete first-run onboarding and quickstart
  # "CLI command consolidation (`session` vs `sessions`, `commitment` vs `promise`, `message` vs `inbox` vs `handoff`) stays unchanged in this item so existing callers and hooks are not broken."

  Scenario: The overview and root help describe general agent sessions with a quickstart
    Given a clean first-run machine with the harnesses "claude, codex, agy"
    When the user runs "rel --help"
    Then the project overview and the help describe AI agent sessions across harnesses and machines
    And the project overview and the help carry an early-stage caveat
    And the project overview and the help show the 3-step quickstart

  Scenario: A dry run reports the plan without touching any file
    Given a clean first-run machine with the harnesses "claude, codex, agy"
    And existing unrelated harness hooks and MCP servers
    And a recorded harness transcript
    When the user runs "rel init --dry-run"
    Then the setup command succeeds
    And the output plans configuration, hook, MCP and scan actions
    And no file in the home directory was created or changed

  Scenario: First run wires detected harnesses and preserves unrelated entries
    Given a clean first-run machine with the harnesses "claude, codex, agy"
    And existing unrelated harness hooks and MCP servers
    And a recorded harness transcript
    When the user runs "rel init"
    Then the setup command succeeds
    And safe default configuration and host probe results are written
    And every modified harness config has a backup of its earlier content
    And Relajo hooks and the Relajo MCP server are wired for the detected harnesses
    And all unrelated hooks and MCP servers are preserved
    And the recorded session is indexed
    And the output has a passing readiness summary

  Scenario: Running setup again is idempotent and keeps customized values
    Given a clean first-run machine with the harnesses "claude, codex, agy"
    And existing unrelated harness hooks and MCP servers
    And a customized Relajo configuration
    When the user runs "rel init"
    And the harness files are remembered
    And the user runs "rel init"
    Then the setup command succeeds
    And each Relajo hook and MCP server is registered exactly once
    And the harness files and backups did not change
    And the customized Relajo configuration is unchanged

  Scenario: Absent harnesses are skipped cleanly
    Given a clean first-run machine with the harnesses "claude"
    When the user runs "rel init"
    Then the setup command succeeds
    And the output marks "codex" and "agy" as not detected
    And nothing was created for codex or agy
