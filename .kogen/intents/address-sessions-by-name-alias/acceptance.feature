# Request: "Keep all existing UUID-based commands, MCP tools, and catalog sync behavior unchanged."
Feature: Address sessions across hosts by named alias

  Scenario: An alias is given at start and later, moves between sessions and works wherever an id is accepted
    Given a machine with a stub claude harness and an existing session
    When a session is started under the alias "outreach"
    Then the alias "outreach" names the started session
    When the alias "outreach" is moved to the existing session
    Then the alias "outreach" names the existing session only
    And check, message, show and fleet accept and display "outreach" for the existing session
    And the agent tools accept and display "outreach" for the existing session
    When an agent names the started session "distribution" and then clears it
    Then the alias "distribution" is unknown

  Scenario: Aliases travel with the session catalog to another host
    Given two machines where "farbox" owns a session named "outreach"
    When the catalog of "farbox" is exported and imported locally
    Then the local machine resolves "outreach" to that session on "farbox" and messages it there
    When "farbox" moves "outreach" to another session and the local machine syncs
    Then the local machine resolves "outreach" to the other session on "farbox"
    When "farbox" clears "outreach" and the local machine syncs
    Then the alias "outreach" is unknown

  Scenario: Unknown aliases fail clearly and UUID calls behave as before
    Given a machine with a stub claude harness and an existing session
    Then every command and tool given the alias "nobody" says it is unknown
    And calls by UUID work without any alias in their output
