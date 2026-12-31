# model: none — messages and reminders keep their existing deliver-once state; only the hook payload format and install location are new
Feature: Global camelCase hooks

  Scenario Outline: Installing global hooks writes only the machine-level configuration
    Given an isolated machine with a project directory
    When the hooks for "<harness>" are installed globally
    Then "<file>" in the user home runs the "<first>" and "stop" hooks
    And the project directory is unchanged

    Examples:
      | harness | file                      | first          |
      | agy     | .gemini/config/hooks.json | pre-invocation |
      | claude  | .claude/settings.json     | pre-tool-use   |

  Scenario: A camelCase pre-invocation receives peer messages and compaction reminders
    Given an isolated machine with a project directory
    And a compacted session with a standing rule and a pending peer message
    When the pre-invocation hook receives a camelCase payload with a tool call
    Then the response has a decision and injected steps with the message and the standing rule

  Scenario: A camelCase stop returns the stop summary and pending steps
    Given an isolated machine with a project directory
    And a session with a pending peer message
    When the stop hook receives a camelCase payload
    Then the response has a decision, the stop summary and an injected step with the message

  # "Existing project-local hook installation and snake-case hook payloads continue to work unchanged."
  Scenario: Project-local installation and snake-case payloads still work
    Given an isolated machine with a project directory
    And a session with a pending peer message
    When the hooks for "agy" are installed in the project
    Then ".agents/hooks.json" in the project runs the "pre-invocation" and "stop" hooks
    And a snake-case pre-invocation delivers the message as additional context
