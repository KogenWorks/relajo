Feature: Run tool calls concurrently and speed up job wait

  # model: model.qnt covers concurrent tool call dispatch, per-call timeouts, serialized responses, and prompt job wait wakeup

  Background:
    Given a concurrent tool server environment with a slow remote host stub

  Scenario: An independent tool call completes while another tool call is blocked
    When a slow remote status tool call is blocked in progress
    Then a second independent status tool call completes before the slow call is released
    And releasing the slow call returns its valid response on the same stream

  Scenario: A tool call exceeding its timeout returns a timeout error without hanging the server
    When a slow remote status tool call exceeds the configured tool timeout
    Then the timed out call returns a timeout error
    And a subsequent independent tool call still succeeds on the same server

  Scenario: Waiting on a local job returns promptly without lease reaping or remote host polling
    When waiting on a local job with an expired lease and an unconfigured remote job times out
    Then the expired local job remains running and the remote job has no wait reason
    And waiting on a running local job returns promptly when the job ends
