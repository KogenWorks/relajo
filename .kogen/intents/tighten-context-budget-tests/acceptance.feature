# model: none — byte limits on single outputs, with no state, order or concurrency
@tighten-context-budget-tests
Feature: Context budget tests are tight

  Scenario: Automated tests fail when reads, tools/list or instructions outgrow their budgets
    When tighten-context-budget-tests: the Go tests run with each of these growths:
      | default list and status reads may reach 1900 bytes |
      | the MCP tools/list response grows by 200 bytes     |
      | the MCP instructions grow by 10 bytes              |
    Then tighten-context-budget-tests: the tests report a broken budget for:
      | default list and status reads may reach 1900 bytes | sessions list   |
      | default list and status reads may reach 1900 bytes | job list        |
      | default list and status reads may reach 1900 bytes | relajo_sessions |
      | default list and status reads may reach 1900 bytes | relajo_status   |
      | the MCP tools/list response grows by 200 bytes     | tools/list      |
      | the MCP instructions grow by 10 bytes              | instructions    |
