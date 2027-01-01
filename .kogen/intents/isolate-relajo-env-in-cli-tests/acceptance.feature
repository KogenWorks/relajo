# model: none — test process environment isolation is stateless and runs once before each test package executes
Feature: Isolate inherited Relajo env vars in CLI tests

  Scenario: Running go test ./... inside a Relajo-spawned worker passes
    Given a shell environment with inherited Relajo worker variables set
    When go test ./... is run without unsetting RELAJO_ variables
    Then the test suite exits 0

  Scenario: Running go test ./... in a plain shell continues to pass
    Given a plain shell environment without any RELAJO_ variables set
    When go test ./... is run
    Then the test suite exits 0
