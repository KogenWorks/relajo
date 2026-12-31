# model: none — messages keep their existing deliver-once state; only the config and response shapes change
# "Existing hook configurations and responses for other hook hosts stay unchanged."
Feature: Strict camelCase hook config and responses

  Scenario: Global installation writes a named hook with flat event arrays
    Given a fresh strict hook machine
    When the strict host hooks are installed globally
    Then the strict host configuration has a named hook with flat "PreInvocation" and "Stop" arrays

  Scenario: A PreInvocation response has no decision
    Given a fresh strict hook machine
    And a strict host session with a pending message
    When the strict host sends a "PreInvocation" event to "pre-invocation"
    Then the response has only injected steps and termination behavior, carrying the message

  Scenario: A Stop response carries pending messages in the reason
    Given a fresh strict hook machine
    And a strict host session with a pending message
    When the strict host sends a "Stop" event to "stop"
    Then the response has only a continue decision and a reason carrying the message

  Scenario: Another hook host keeps its configuration and responses
    Given a fresh strict hook machine
    And a strict host session with a pending message
    When the "claude" hooks are installed globally on the strict hook machine
    Then the other host configuration keeps matcher entries under "hooks"
    And a snake-case pre-invocation on the strict hook machine returns additional context with the message
