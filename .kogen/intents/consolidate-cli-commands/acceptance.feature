# model: none — the request renames and regroups CLI commands and adds no state, order or concurrency
Feature: One canonical top-level command per concept

  Scenario: Top-level help lists one command per concept
    Given a fresh machine with the consolidated rel binary
    When the top-level help is requested
    Then the help lists the commands "sessions, message, commitment"
    And the help does not list the commands "session, promise, inbox, handoff"
    And each of the removed commands "session, promise, inbox, handoff" is refused as unknown

  Scenario: All subcommands work under their single canonical parent
    Given a fresh machine with the consolidated rel binary
    Then sessions are started, resumed, stopped, listed, found and shown under "sessions"
    And messages are sent, read and handed off under "message"
    And commitments are recorded and listed under "commitment"

  Scenario: README examples and generated hook commands run with canonical commands only
    Given a fresh machine with the consolidated rel binary
    Then every rel example in the README is canonical and succeeds
    And every generated hook command is canonical and succeeds
