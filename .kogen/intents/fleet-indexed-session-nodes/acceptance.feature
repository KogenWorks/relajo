Feature: Speed up fleet view on large history

  # model: none — a read-only query change with no new state, ordering or concurrency
  # Unchanged behaviour: "Load only active, job-linked, named, and parent sessions for the default fleet view and read transcripts only for the sessions displayed, keeping --full unchanged."
  # Line 1: a historical row that cannot be decoded shows that it is not loaded; SQLite's own row visits are not visible to a user and are covered by a query plan test in runner.

  Scenario: Default fleet loads no unrelated historical session
    Given a fleet history for indexed loading
    And a historical session record that cannot be loaded
    When I take the default fleet view with the command and the tool
    Then both default views show exactly the displayed sessions

  Scenario: Default fleet output is unchanged for active, named and job-linked sessions
    Given a fleet history for indexed loading
    When I take the default fleet view with the command and the tool
    Then both default views show exactly the displayed sessions
    And the full fleet view still shows every historical session
