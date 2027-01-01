Feature: Allow relajo_wait to exceed default MCP timeout
  # model: none — stateless per-call timeout exemption for relajo_wait using existing JobWait
  # note: scenarios scale the 45s wait / 35s finish / 30s default timeout to 700ms / 400ms / 250ms via --tool-timeout so acceptance completes quickly while testing the exact boundary

  Scenario: relajo_wait completes after the default tool timeout when the job finishes within the requested wait
    Given an MCP wait timeout test environment with a 250ms default tool timeout
    When relajo_wait is called with a 700ms wait on a job that finishes after 400ms
    Then relajo_wait returns the completed job result without a timeout error

  Scenario: relajo_wait returns a clean timeout status after the requested wait when the job is still running
    Given an MCP wait timeout test environment with a 250ms default tool timeout
    When relajo_wait is called with a 600ms wait on a job that stays running
    Then relajo_wait returns a clean still-running timeout status after the requested wait

  Scenario: other MCP tools continue to enforce the default tool timeout
    Given an MCP wait timeout test environment with a 250ms default tool timeout
    When relajo_status is called on a slow remote job that ignores cancellation
    Then relajo_status fails with a tool timeout error at the default tool timeout
