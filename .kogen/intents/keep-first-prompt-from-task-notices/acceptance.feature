# model: none — one stored field per session, set by the first real prompt; no concurrency
Feature: Keep task notices out of the first prompt

  Scenario: A later task notice leaves the first prompt alone
    Given keep-first-prompt-from-task-notices: a claude session
    When keep-first-prompt-from-task-notices: the user submits "fix the flaky login test"
    And keep-first-prompt-from-task-notices: a task notice arrives
    Then keep-first-prompt-from-task-notices: the session list shows the first prompt "fix the flaky login test"

  Scenario: A session opened by a task notice shows nothing until a real message exists
    Given keep-first-prompt-from-task-notices: a claude session
    When keep-first-prompt-from-task-notices: a task notice arrives
    Then keep-first-prompt-from-task-notices: the session list shows no first prompt
    When keep-first-prompt-from-task-notices: the user submits "update the changelog"
    Then keep-first-prompt-from-task-notices: the session list shows the first prompt "update the changelog"

  Scenario: A scanned transcript that starts with a task notice shows the next real message
    Given keep-first-prompt-from-task-notices: a claude session
    When keep-first-prompt-from-task-notices: a transcript holding a task notice and then "update the changelog" is scanned
    Then keep-first-prompt-from-task-notices: the session list shows the first prompt "update the changelog"

  Scenario: A scanned transcript holding only a task notice shows nothing
    Given keep-first-prompt-from-task-notices: a claude session
    When keep-first-prompt-from-task-notices: a transcript holding only a task notice is scanned
    Then keep-first-prompt-from-task-notices: the session list shows no first prompt
