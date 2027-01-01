# model: none — each hook call is one independent decision with no state, order or concurrency
# "Non-orchestrator (direct) mode remains unblocked."
@block-native-subagent-and-polling-bypasses
Feature: Orchestrator sessions cannot bypass Relajo spawn and wait

  Scenario Outline: An orchestrator cannot spawn a native subagent
    Given bypass guard: an interactive "<harness>" session in "orchestrator" mode
    When bypass guard: the session calls the native subagent tool "<tool>"
    Then bypass guard: the call is blocked pointing to relajo_spawn and relajo_wait

    Examples:
      | harness | tool            |
      | claude  | Agent           |
      | claude  | Task            |
      | agy     | invoke_subagent |

  Scenario Outline: An orchestrator cannot run a worker CLI or a sleep polling loop
    Given bypass guard: an interactive "<harness>" session in "orchestrator" mode
    When bypass guard: the session runs the shell command:
      """
      <command>
      """
    Then bypass guard: the call is blocked pointing to relajo_spawn and relajo_wait

    Examples:
      | harness | command                                                   |
      | claude  | claude -p 'fix it' # direct                               |
      | claude  | timeout 600 codex exec 'fix it'                           |
      | claude  | agy --print 'fix it'                                      |
      | claude  | while true; do rel job list; sleep 5; done                |
      | claude  | while sleep 5; do rel job list; done                      |
      | claude  | until ! sleep 5; do rel job list; done                    |
      | claude  | bash -c 'while true; do rel job list; sleep 5; done'      |
      | claude  | (while true; do rel job list; sleep 5; done)              |
      | claude  | while true; do bash -c 'sleep 5'; done                    |
      | agy     | codex exec 'fix it'                                       |
      | agy     | claude -p 'fix it'                                        |
      | agy     | while true; do rel job list; sleep 5; done                |

  Scenario Outline: An orchestrator keeps ordinary shell commands
    Given bypass guard: an interactive "<harness>" session in "orchestrator" mode
    When bypass guard: the session runs the shell command:
      """
      <command>
      """
    Then bypass guard: the call is allowed

    Examples:
      | harness | command                              |
      | claude  | ls                                   |
      | claude  | sleep 2                              |
      | claude  | for f in a b; do echo sleep; done # direct |
      | agy     | ls                                   |

  Scenario Outline: A direct session is not blocked
    Given bypass guard: an interactive "<harness>" session in "direct" mode
    When bypass guard: the session calls the native subagent tool "<tool>"
    Then bypass guard: the call is allowed
    When bypass guard: the session runs the shell command:
      """
      claude -p 'fix it'
      """
    Then bypass guard: the call is allowed
    When bypass guard: the session runs the shell command:
      """
      while sleep 5; do rel job list; done
      """
    Then bypass guard: the call is allowed

    Examples:
      | harness | tool            |
      | claude  | Agent           |
      | agy     | invoke_subagent |
