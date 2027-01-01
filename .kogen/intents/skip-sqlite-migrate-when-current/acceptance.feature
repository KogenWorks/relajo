Feature: Skip SQLite migrate when current

  Scenario: Opening an already-initialized database skips schema DDL statements
    Given a rel database initialized by a first rel command
    And a table and an index are then removed from that database behind rel's back
    When rel opens that database again
    Then the removed table and index have not been recreated

  Scenario: Opening a fresh database creates all tables and indexes
    Given a path where no rel database exists yet
    When rel opens that database
    Then the database has every rel table and index

  Scenario: Opening an older database migrates all tables and indexes
    Given a rel database written by an older release with stored capability "build"
    When rel opens that database
    Then the database has every rel table and index
    And every table has the same columns as in a freshly created database
    And the stored capability "build" is still there
    And a table and an index removed afterwards are not recreated by the next rel command
