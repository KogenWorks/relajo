Feature: Redirect native send_message to relajo_message

  This feature tells a session to answer peer messages through relajo_message and refuses native send_message calls that target a Relajo peer.

  Background:
    Given redirect-native-send-message-to-relajo: an isolated machine with rel

  Scenario Outline: A hook injecting a peer message adds the reply hint
    Given redirect-native-send-message-to-relajo: a "<harness>" session "5b0f7a52-3c1e-4c55-9d0a-2f6e8c1b4a90"
    And redirect-native-send-message-to-relajo: the message "please rebase first" from "9c1d2e30-1111-4222-8333-944455566677" waits for session "5b0f7a52-3c1e-4c55-9d0a-2f6e8c1b4a90"
    When redirect-native-send-message-to-relajo: the "<harness>" hook "<event>" runs for session "5b0f7a52-3c1e-4c55-9d0a-2f6e8c1b4a90"
    Then redirect-native-send-message-to-relajo: the hook output holds "please rebase first" and "relajo_message"

    Examples:
      | harness | event              |
      | claude  | user-prompt-submit |
      | claude  | post-tool-use      |
      | claude  | stop               |
      | agy     | pre-invocation     |
      | agy     | stop               |

  Scenario: Only a message with a sender to answer carries the reply hint
    Given redirect-native-send-message-to-relajo: a "claude" session "5b0f7a52-3c1e-4c55-9d0a-2f6e8c1b4a90"
    And redirect-native-send-message-to-relajo: the message "nightly build is green" with no sender waits for session "5b0f7a52-3c1e-4c55-9d0a-2f6e8c1b4a90"
    When redirect-native-send-message-to-relajo: the "claude" hook "user-prompt-submit" runs for session "5b0f7a52-3c1e-4c55-9d0a-2f6e8c1b4a90"
    Then redirect-native-send-message-to-relajo: the hook output holds "nightly build is green" and no "relajo_message"
    Given redirect-native-send-message-to-relajo: the message "please rebase first" from "9c1d2e30-1111-4222-8333-944455566677" waits for session "5b0f7a52-3c1e-4c55-9d0a-2f6e8c1b4a90"
    When redirect-native-send-message-to-relajo: the "claude" hook "user-prompt-submit" runs for session "5b0f7a52-3c1e-4c55-9d0a-2f6e8c1b4a90"
    Then redirect-native-send-message-to-relajo: the hook output holds "please rebase first" and "relajo_message"

  Scenario Outline: The installed Claude Code hooks refuse SendMessage to a Relajo peer
    Given redirect-native-send-message-to-relajo: a "claude" session "5b0f7a52-3c1e-4c55-9d0a-2f6e8c1b4a90"
    And redirect-native-send-message-to-relajo: a "claude" session "9c1d2e30-1111-4222-8333-944455566677" with the alias "reviewer"
    And redirect-native-send-message-to-relajo: a queued job
    And redirect-native-send-message-to-relajo: the Claude Code hooks are installed
    When redirect-native-send-message-to-relajo: session "5b0f7a52-3c1e-4c55-9d0a-2f6e8c1b4a90" with role "<role>" calls SendMessage to "<recipient>"
    Then redirect-native-send-message-to-relajo: the Claude Code call is refused pointing to "relajo_message"

    Examples:
      | recipient                            | role         |
      | reviewer                             | orchestrator |
      | 9c1d2e30-1111-4222-8333-944455566677 | worker       |
      | the queued job                       | direct       |

  Scenario: Claude Code child subagents stay reachable with SendMessage
    Given redirect-native-send-message-to-relajo: a "claude" session "5b0f7a52-3c1e-4c55-9d0a-2f6e8c1b4a90"
    And redirect-native-send-message-to-relajo: a "claude" session "9c1d2e30-1111-4222-8333-944455566677" with the alias "reviewer"
    And redirect-native-send-message-to-relajo: a "claude" session "7a1e4c55-2b6d-4e0f-9a31-5c8d0e2f4b6a" with the alias "auditor"
    And redirect-native-send-message-to-relajo: session "5b0f7a52-3c1e-4c55-9d0a-2f6e8c1b4a90" has spawned the child subagent "reviewer"
    And redirect-native-send-message-to-relajo: the Claude Code hooks are installed
    When redirect-native-send-message-to-relajo: session "5b0f7a52-3c1e-4c55-9d0a-2f6e8c1b4a90" with role "orchestrator" calls SendMessage to "a3f9c2e1d4b5a6c7d"
    Then redirect-native-send-message-to-relajo: the Claude Code call is allowed
    When redirect-native-send-message-to-relajo: session "5b0f7a52-3c1e-4c55-9d0a-2f6e8c1b4a90" with role "orchestrator" calls SendMessage to "researcher"
    Then redirect-native-send-message-to-relajo: the Claude Code call is allowed
    When redirect-native-send-message-to-relajo: session "5b0f7a52-3c1e-4c55-9d0a-2f6e8c1b4a90" with role "orchestrator" calls SendMessage to "reviewer"
    Then redirect-native-send-message-to-relajo: the Claude Code call is allowed
    When redirect-native-send-message-to-relajo: session "5b0f7a52-3c1e-4c55-9d0a-2f6e8c1b4a90" with role "orchestrator" calls SendMessage to "auditor"
    Then redirect-native-send-message-to-relajo: the Claude Code call is refused pointing to "relajo_message"

  Scenario: The installed Antigravity hooks refuse send_message to a Relajo peer
    Given redirect-native-send-message-to-relajo: an "agy" session "c1d866d3-d315-4cf3-9a24-9cbe5c06baad"
    And redirect-native-send-message-to-relajo: a "claude" session "9c1d2e30-1111-4222-8333-944455566677" with the alias "reviewer"
    And redirect-native-send-message-to-relajo: the Antigravity hooks are installed
    When redirect-native-send-message-to-relajo: conversation "c1d866d3-d315-4cf3-9a24-9cbe5c06baad" rooted in "c1d866d3-d315-4cf3-9a24-9cbe5c06baad" calls send_message to "reviewer"
    Then redirect-native-send-message-to-relajo: the Antigravity call is refused pointing to "relajo_message"
    When redirect-native-send-message-to-relajo: conversation "c1d866d3-d315-4cf3-9a24-9cbe5c06baad" rooted in "c1d866d3-d315-4cf3-9a24-9cbe5c06baad" calls send_message to "9c1d2e30-1111-4222-8333-944455566677"
    Then redirect-native-send-message-to-relajo: the Antigravity call is refused pointing to "relajo_message"

  Scenario: Antigravity subagents and their parent stay reachable with send_message
    Given redirect-native-send-message-to-relajo: an "agy" session "c1d866d3-d315-4cf3-9a24-9cbe5c06baad"
    And redirect-native-send-message-to-relajo: the subagent "d941295a-8f55-4f41-9285-f46cbb76e1c8" of conversation "c1d866d3-d315-4cf3-9a24-9cbe5c06baad" has started
    And redirect-native-send-message-to-relajo: an "agy" session "7a1e4c55-2b6d-4e0f-9a31-5c8d0e2f4b6a"
    And redirect-native-send-message-to-relajo: the Antigravity hooks are installed
    When redirect-native-send-message-to-relajo: conversation "c1d866d3-d315-4cf3-9a24-9cbe5c06baad" rooted in "c1d866d3-d315-4cf3-9a24-9cbe5c06baad" calls send_message to "d941295a-8f55-4f41-9285-f46cbb76e1c8"
    Then redirect-native-send-message-to-relajo: the Antigravity call is allowed
    When redirect-native-send-message-to-relajo: conversation "d941295a-8f55-4f41-9285-f46cbb76e1c8" rooted in "c1d866d3-d315-4cf3-9a24-9cbe5c06baad" calls send_message to "c1d866d3-d315-4cf3-9a24-9cbe5c06baad"
    Then redirect-native-send-message-to-relajo: the Antigravity call is allowed
    When redirect-native-send-message-to-relajo: conversation "c1d866d3-d315-4cf3-9a24-9cbe5c06baad" rooted in "c1d866d3-d315-4cf3-9a24-9cbe5c06baad" calls send_message to "7a1e4c55-2b6d-4e0f-9a31-5c8d0e2f4b6a"
    Then redirect-native-send-message-to-relajo: the Antigravity call is refused pointing to "relajo_message"
