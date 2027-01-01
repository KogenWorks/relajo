# model: none — one title is written before one launch; there is no state, order or concurrency to model
@set-terminal-tab-title
Feature: Terminal tab title on session open and resume

  Background:
    Given a titled machine with a stub claude and codex

  Scenario: Acceptance 1 - opening with an alias on a terminal titles the tab before the harness starts
    When the titled user runs "sessions open claude --mode orchestrator --alias outreach" on a terminal
    Then the tab title "outreach · claude" is set before the harness starts

  Scenario: Acceptance 1 - opening without an alias titles the tab with the short session id
    When the titled user runs "sessions open claude --mode direct" on a terminal
    Then the tab title names the short id of the launched claude session

  Scenario: Acceptance 1 - resuming on a terminal titles the tab with the alias
    Given a titled claude session with the alias "factory"
    When the titled user resumes that session on a terminal
    Then the tab title "factory · claude" is set before the harness starts

  Scenario: Acceptance 1 - control characters are stripped from the title
    Given a titled codex session whose id holds control characters
    When the titled user resumes that session on a terminal
    Then the tab title "abcdefgh · codex" is set before the harness starts

  Scenario Outline: Acceptance 2 - print, message and non-terminal output carry no escape sequences
    Given a titled claude session with the alias "factory"
    When the titled user runs "<command>" <output>
    Then the output holds no escape sequences

    Examples:
      | command                                         | output        |
      | sessions open claude --mode direct --print      | on a terminal |
      | sessions open claude --mode direct              | through a pipe |
      | sessions resume factory --print                 | on a terminal |
      | sessions resume factory                         | through a pipe |
      | sessions resume factory --message hello         | on a terminal |
