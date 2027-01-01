Feature: Repair flaky TestMCPServerToolCallTimeout on main

  This feature ensures TestMCPServerToolCallTimeout does not fail its post-timeout relajo_sessions call with a 120ms deadline under the race detector and still times out before readResponse's 5s deadline.

  Scenario: TestMCPServerToolCallTimeout uses a non-tight ToolTimeout and passes under race detector
    Given repair-main-d09a81c2: the MCP concurrency test file exists
    Then repair-main-d09a81c2: TestMCPServerToolCallTimeout uses a ToolTimeout greater than 120ms and less than 5s
    And repair-main-d09a81c2: TestMCPServerToolCallTimeout passes under go test -race
