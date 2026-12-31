# model: none — each hook call is one independent decision with no state, order or concurrency
# "Destructive shell commands and long-sleep commands remain blocked by the pre-tool-use hook in both normal interactive sessions and coordinator-mode sessions."
@scope-coordinator-shell-guard
Feature: The coordinator shell guard applies only in coordinator mode

  A session opts into coordinator mode with RELAJO_ROLE=coordinator.

  Scenario: A normal session runs a safe command without the direct comment
    Given a normal interactive session with the pre-tool-use hook
    When the hook checks the shell command "ls -la"
    Then the hook allows the shell command

  Scenario: A coordinator session needs the direct comment
    Given a coordinator-mode session with the pre-tool-use hook
    When the hook checks the shell command "ls -la"
    Then the hook blocks the shell command mentioning "# direct"
    When the hook checks the shell command "ls -la # direct"
    Then the hook allows the shell command

  Scenario Outline: Destructive and long-sleep commands stay blocked
    Given a <session> session with the pre-tool-use hook
    When the hook checks the shell command "<command>"
    Then the hook blocks the shell command mentioning "<reason>"

    Examples:
      | session            | command                                | reason     |
      | normal interactive | git push --force origin main           | force-push |
      | normal interactive | git push --force origin main # direct  | force-push |
      | normal interactive | sleep 60                               | long sleep |
      | normal interactive | sleep 60 # direct                      | long sleep |
      | coordinator-mode   | git push --force origin main           | force-push |
      | coordinator-mode   | git push --force origin main # direct  | force-push |
      | coordinator-mode   | sleep 60                               | long sleep |
      | coordinator-mode   | sleep 60 # direct                      | long sleep |
