@tmux-wrap-interactive-sessions
Feature: Keep interactive sessions alive across drops

  Background:
    Given a tmux-wrap machine with a stub claude

  Scenario: Acceptance 1 - opening on a host with tmux runs the harness in a named tmux session
    Given the tmux-wrap target host has tmux
    When the tmux-wrap user opens a claude session with the alias "keeper"
    Then the tmux-wrap harness runs inside the tmux session named after its session id

  Scenario: Acceptance 1 - opening on a host without tmux runs the harness directly
    When the tmux-wrap user opens a claude session with the alias "keeper"
    Then the tmux-wrap harness runs outside tmux

  Scenario: Acceptance 2 - resuming after a dropped terminal reattaches to the running session
    Given the tmux-wrap target host has tmux
    And the tmux-wrap user opens a claude session with the alias "keeper"
    When the tmux-wrap terminal drops
    And the tmux-wrap user resumes "keeper" on a new terminal
    Then the tmux-wrap user is talking to the harness that was started first

  Scenario: Acceptance 2 - resuming a remote session reattaches after an SSH drop and a cold cache
    Given the tmux-wrap target host has tmux
    And a tmux-wrap claude session "faraway" owned by a remote host
    And the tmux-wrap user resumes "faraway" on a new terminal
    When the tmux-wrap terminal drops
    And the tmux-wrap session "faraway" has been idle past its cache lifetime
    And the tmux-wrap user resumes "faraway" on a new terminal
    Then the tmux-wrap user is talking to the harness that was started first
