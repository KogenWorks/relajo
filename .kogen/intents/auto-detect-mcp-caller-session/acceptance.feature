@auto-detect-mcp-caller-session
Feature: Relajo MCP identifies the calling conversation

  This feature makes messages and workers sent through Relajo MCP carry the calling conversation's id without any setup, while a chosen sender still wins.

  Background:
    Given auto-detect-mcp-caller-session: a machine with the receiver session "receiver-session"

  Scenario: Each harness is the sender of its messages and the parent of its workers
    When auto-detect-mcp-caller-session: these MCP clients each send a message to "receiver-session" and spawn a worker
      | client                | RELAJO_SESSION | CLAUDE_CODE_SESSION_ID | claude record | claude config dir | worker job of | calling harness | its conversation |
      | claude                |                | claude-conv            |               |                   |               |                 |                  |
      | claude cleared        |                | claude-start           | claude-now    |                   |               |                 |                  |
      | opened by rel cleared | launch-id      | launch-id              | launch-now    | custom            |               |                 |                  |
      | codex                 |                |                        |               |                   |               | codex           | codex-thread     |
      | agy under claude      |                | outer-claude           |               |                   |               | agy subagent    | agy-conv         |
      | chosen sender         | chosen-sender  | claude-conv            | claude-now    |                   |               | codex           | codex-thread     |
      | relajo worker         | worker-parent  |                        |               |                   | worker-parent | agy subagent    | agy-worker       |
      | worker chosen sender  | chosen-sender  |                        |               |                   | worker-parent | agy subagent    | agy-worker       |
      | unidentified client   |                |                        |               |                   |               |                 |                  |
    Then auto-detect-mcp-caller-session: the message sender and the worker parent of each client are
      | client                | session       |
      | claude                | claude-conv   |
      | claude cleared        | claude-now    |
      | opened by rel cleared | launch-now    |
      | codex                 | codex-thread  |
      | agy under claude      | agy-conv      |
      | chosen sender         | chosen-sender |
      | relajo worker         | agy-worker    |
      | worker chosen sender  | chosen-sender |
      | unidentified client   |               |

  Scenario: A running MCP server follows the conversation of each call
    When auto-detect-mcp-caller-session: a Claude Code MCP server started in "claude-before" sends "first" to "receiver-session"
    And auto-detect-mcp-caller-session: the Claude Code conversation is replaced by "claude-after" and the same server sends "second" to "receiver-session"
    And auto-detect-mcp-caller-session: one Codex MCP server sends "third" from thread "thread-one" and "fourth" from thread "thread-two" to "receiver-session"
    Then auto-detect-mcp-caller-session: the message "first" is from "claude-before"
    And auto-detect-mcp-caller-session: the message "second" is from "claude-after"
    And auto-detect-mcp-caller-session: the message "third" is from "thread-one"
    And auto-detect-mcp-caller-session: the message "fourth" is from "thread-two"

  Scenario: A requested notification goes back to the calling conversation
    When auto-detect-mcp-caller-session: these MCP clients each send a message to "receiver-session" asking to be notified
      | client        | RELAJO_SESSION | codex thread  |
      | codex         |                | notify-thread |
      | chosen sender | chosen-sender  | other-thread  |
    Then auto-detect-mcp-caller-session: the open handoff of each client is from and notifies
      | client        | session       |
      | codex         | notify-thread |
      | chosen sender | chosen-sender |
