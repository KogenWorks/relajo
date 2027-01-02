Feature: Guardrail events

  Scenario: A force push is denied
    Given a session without an override for the command
    When the session runs "git push --force"
    Then the command is denied
    And a "guard_denial" event is recorded

  Scenario: An owner override lets a destructive command pass the destructive rule
    Given a valid override for the exact command "git push --force # direct"
    When a session runs that command
    Then a "guard_override" event is recorded
    And the command is allowed

  Scenario Outline: A worker command is denied
    Given a worker session
    When it runs "<command>"
    Then the command is denied
    And a "guard_denial" event is recorded

    Examples:
      | command      |
      | sleep 60     |
      | codex exec x |

  Scenario: A coordinator shell command needs the direct tag
    Given a session opted into coordinator mode
    When it runs "make deploy" without "# direct"
    Then the command is denied
    And a "guard_denial" event is recorded

  Scenario: A coordinator runs routine commands without the direct tag
    Given a session opted into coordinator mode
    When it runs "git status && go test ./..." without "# direct"
    Then the command is allowed

  Scenario: A coordinator cannot bypass a hard block with the direct tag
    Given a session opted into coordinator mode
    When it runs "git reset --hard # direct"
    Then the command is denied
    And a "guard_denial" event is recorded

  Scenario: A human interactive session is a coordinator by default
    Given an interactive session started by a human without a configured role
    When it runs "make deploy" without "# direct"
    Then the command is denied

  Scenario: A headless or subagent session is a worker
    Given a session whose harness reports it as headless or as a subagent
    When it runs "make deploy" without "# direct"
    Then the command is allowed

  Scenario: An orchestrator cannot use native subagent tools
    Given a session opened in orchestrator mode
    When it calls a native subagent tool
    Then the call is denied with a pointer to "relajo_spawn" and "relajo_wait"
    And a "guard_denial" event is recorded

  Scenario: An interactive session cannot use native subagent tools by default
    Given an interactive session started by a human without a configured role
    When it calls a native subagent tool
    Then the call is denied with a pointer to "relajo_spawn" and "relajo_wait"

  Scenario: A resumed interactive session is an orchestrator by default
    Given an interactive session in the catalog
    When it is resumed without a mode
    Then it runs in orchestrator mode

  Scenario Outline: An orchestrator cannot bypass spawn and wait in the shell
    Given a session opened in orchestrator mode
    When it runs "<command>"
    Then the command is denied with a pointer to "relajo_spawn" and "relajo_wait"
    And a "guard_denial" event is recorded

    Examples:
      | command                          |
      | claude -p x                      |
      | while sleep 5; do make t; done   |

  Scenario: A direct session is not blocked
    Given a session opened in direct mode
    When it runs a shell command or calls a native tool that sends nothing to a Relajo peer
    Then the call is allowed

  Scenario: A native send to a Relajo peer is refused
    Given a session in any role and a peer that this machine's database knows
    When it sends to that peer with "SendMessage" or "send_message"
    Then the call is denied with a pointer to "relajo_message"
    And a "guard_denial" event is recorded

  Scenario: A child subagent stays reachable with a native send
    Given a session that has a child subagent
    When it sends to the child subagent with "SendMessage" or "send_message"
    Then the call is allowed

  Scenario: Large tool output is spooled
    Given a tool output larger than the spool threshold
    When the post tool use hook handles it
    Then the output is saved unchanged to a file
    And an "output_spool" event is recorded

  Scenario: A stuck worker is reported to its parent once
    Given a worker session with a parent that is stuck
    When the runner checks running workers twice
    Then the parent receives one "stuck" message
    And one "stuck_detected" event is recorded
