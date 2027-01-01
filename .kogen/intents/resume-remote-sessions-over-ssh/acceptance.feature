# model: none — a single command builds one resume command from a stored session record
# "Local sessions still print the local resume command."
@resume-remote-sessions-over-ssh
Feature: Resume remote sessions over SSH

  Scenario Outline: Printing the resume command of a remote session targets its owning host
    Given an aliased <harness> session owned by the remote host recorded as "<recorded host>"
    When I print the resume command for that alias
    Then the printed command is ssh -t to the remote host running "<resume command>" in a login shell
    And running that printed command resumes the session on the remote host

    Examples:
      | harness | recorded host     | resume command         |
      | agy     | studio-box.local  | agy --conversation     |
      | claude  | studio            | claude --resume        |
      | codex   | studio-box.local  | codex resume           |

  Scenario: Resuming a remote alias attaches over SSH
    Given an aliased agy session owned by the remote host recorded as "studio-box.local"
    When I resume that alias
    Then the session was resumed on the remote host and not on this machine

  Scenario Outline: Local sessions still print the local resume command
    Given an aliased <harness> session owned by this machine
    When I print the resume command for that alias
    Then the printed command is the local "<resume command>"

    Examples:
      | harness | resume command     |
      | agy     | agy --conversation |
      | claude  | claude --resume    |
