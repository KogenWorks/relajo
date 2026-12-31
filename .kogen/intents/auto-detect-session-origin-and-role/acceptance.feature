# model: none — each hook call classifies one session from the signals present and decides one command independently
@auto-detect-session-origin-and-role
Feature: Session origin decides the session role

  Scenario Outline: A human-started interactive session is a coordinator by default
    Given an isolated machine without a configured role
    And a human starts an interactive <harness> session
    When the session reports to rel
    Then the session is catalogued as "interactive"
    And the session is guarded as a coordinator
    And no session-ID file was created

    Examples:
      | harness |
      | claude  |
      | codex   |
      | agy     |

  Scenario Outline: A headless or subagent session is a worker
    Given an isolated machine without a configured role
    And a script starts a session identified by <signal>
    When the session reports to rel
    Then the session is catalogued as "worker"
    And the session is not guarded as a coordinator

    Examples:
      | signal                       |
      | the claude print flag        |
      | claude headless history      |
      | the claude entrypoint        |
      | codex exec history           |
      | codex subagent history       |
      | the agy print flag           |

  Scenario: A subagent of an interactive session is a worker
    Given an isolated machine without a configured role
    And a human starts an interactive claude session
    When a subagent of that session runs a command
    Then the hook allows the command

  Scenario Outline: A coordinator runs the tool's own and routine commands
    Given an isolated machine without a configured role
    And a human starts an interactive claude session
    When the session runs "<command>"
    Then the hook allows the command

    Examples:
      | command                                 |
      | rel sessions list                       |
      | rel session start claude -- 'fix it'    |
      | ls -la                                  |
      | cat go.mod                              |
      | git status && git log --oneline -5      |
      | grep -rn TODO . 2>/dev/null             |
      | go build ./...                          |
      | go test ./... 2>&1 \| tail -20          |
      | npm run build                           |

  Scenario Outline: A coordinator is hard-blocked with a reason
    Given an isolated machine without a configured role
    And a human starts an interactive claude session
    When the session runs "<command>"
    Then the hook blocks the command mentioning "<reason>"

    Examples:
      | command                                | reason        |
      | git push --force origin main           | force-push    |
      | git push --force origin main # direct  | force-push    |
      | git reset --hard HEAD~3 # direct       | destructive   |
      | git clean -fdx # direct                | destructive   |
      | sleep 600 # direct                     | long sleep    |
      | claude -p 'do it' # direct             | starting another agent |
      | claude 'do it' # direct                | starting another agent |
      | nohup codex exec 'do it' & # direct    | starting another agent |
      | agy --print 'do it' # direct           | starting another agent |
