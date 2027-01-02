# model: none — each job records one session id when it is created; there is no state, order or concurrency
@record-parent-session-on-jobs
Feature: Jobs record the session that started them

  Scenario Outline: A job started from a session without a parent option
    Given a parent-recording machine
    When the <harness> session "<session>" starts a job with "<command>" and no parent option
    Then the started job shows parent "<session>"

    Examples:
      | harness     | session      | command                     |
      | Claude Code | claude-parent | job add                     |
      | Codex       | codex-parent  | job add                     |
      | Antigravity | agy-parent    | job add                     |
      | Antigravity | agy-starter   | sessions start --background |

  Scenario: A job started through the MCP spawn tool from an Antigravity session
    Given a parent-recording machine
    When the Antigravity session "agy-mcp-parent" starts a job through the MCP spawn tool
    Then the started job shows parent "agy-mcp-parent"
