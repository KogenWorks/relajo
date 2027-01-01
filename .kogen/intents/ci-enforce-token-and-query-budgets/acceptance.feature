@ci-enforce-token-and-query-budgets
Feature: Token and query budgets are enforced by go test

  Scenario: Added tests catch every budget regression
    Given ci-enforce-token-and-query-budgets: the tests that existed before this change
    When ci-enforce-token-and-query-budgets: the added tests run with each of these regressions:
      | an allowed hook call returns output  |
      | the session list grows               |
      | the job list grows                   |
      | the MCP instructions grow            |
      | the MCP tool schemas grow            |
      | the MCP session list grows           |
      | pending messages lose their index    |
      | the job of a session loses its index |
      | queued jobs lose their index         |
    Then ci-enforce-token-and-query-budgets: the added tests pass unchanged and fail for every regression
