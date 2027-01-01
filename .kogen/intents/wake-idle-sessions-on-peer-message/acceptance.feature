@wake-idle-sessions-on-peer-message
Feature: Wake idle sessions on a peer message
  This feature wakes the target of a wake-enabled peer message through its harness.

  Background:
    Given wake-idle-sessions-on-peer-message: an isolated machine with stub harnesses

  Scenario: A Claude session is woken over its messaging socket
    Given wake-idle-sessions-on-peer-message: an idle claude session whose hooks reported a listening messaging socket in "default" mode
    When wake-idle-sessions-on-peer-message: a peer sends "socket-note" to the session with wake
    Then wake-idle-sessions-on-peer-message: the socket receives a user message carrying the text and message id
    And wake-idle-sessions-on-peer-message: the message is marked delivered
    And wake-idle-sessions-on-peer-message: the sending command logs the wake attempt and a delivered outcome

  Scenario: A Claude socket nothing listens on leads to a headless resume
    Given wake-idle-sessions-on-peer-message: an idle claude session whose hooks reported a messaging socket nothing listens on
    When wake-idle-sessions-on-peer-message: a peer sends "stale-note" to the session with wake
    Then wake-idle-sessions-on-peer-message: claude is resumed headlessly with the text
    And wake-idle-sessions-on-peer-message: the message is marked delivered
    And wake-idle-sessions-on-peer-message: the sending command also logs the failed socket attempt
    And wake-idle-sessions-on-peer-message: the sending command logs the wake attempt and a delivered outcome

  Scenario: A Claude session that bypasses permissions is resumed instead of written to
    Given wake-idle-sessions-on-peer-message: an idle claude session whose hooks reported a listening messaging socket in "bypassPermissions" mode
    When wake-idle-sessions-on-peer-message: a peer sends "bypass-note" to the session with wake
    Then wake-idle-sessions-on-peer-message: claude is resumed headlessly with the text
    And wake-idle-sessions-on-peer-message: the socket receives nothing
    And wake-idle-sessions-on-peer-message: the message is marked delivered

  Scenario: A Codex session is woken through the Codex queue
    Given wake-idle-sessions-on-peer-message: an idle codex session
    When wake-idle-sessions-on-peer-message: a peer sends "codex-note" to the session with wake
    Then wake-idle-sessions-on-peer-message: the text is queued on the codex thread and the thread is resumed
    And wake-idle-sessions-on-peer-message: the message is marked delivered
    And wake-idle-sessions-on-peer-message: the sending command logs the wake attempt and a delivered outcome

  Scenario: An idle Antigravity conversation is resumed
    Given wake-idle-sessions-on-peer-message: an idle agy session
    When wake-idle-sessions-on-peer-message: a peer sends "agy-note" to the session with wake
    Then wake-idle-sessions-on-peer-message: agy resumes the conversation with the text
    And wake-idle-sessions-on-peer-message: the message is marked delivered
    And wake-idle-sessions-on-peer-message: the sending command logs the wake attempt and a delivered outcome

  Scenario: rel serve wakes a session once its turn ends
    Given wake-idle-sessions-on-peer-message: an interactive claude session in the middle of a turn
    When wake-idle-sessions-on-peer-message: a peer sends "later-note" to the session with wake
    Then wake-idle-sessions-on-peer-message: nothing is launched and the message is undelivered
    And wake-idle-sessions-on-peer-message: the sending command logs the wake attempt and an outcome short of delivery
    When wake-idle-sessions-on-peer-message: rel serve runs
    Then wake-idle-sessions-on-peer-message: rel serve launches nothing while the session is busy
    When wake-idle-sessions-on-peer-message: the claude turn ends
    Then wake-idle-sessions-on-peer-message: rel serve resumes claude with the text and logs a delivered outcome

  Scenario: An Antigravity conversation is resumed only in RUN_STATE_IDLE
    Given wake-idle-sessions-on-peer-message: an idle agy session
    And wake-idle-sessions-on-peer-message: the Antigravity shared server reports the conversation as "RUN_STATE_RUNNING"
    When wake-idle-sessions-on-peer-message: a peer sends "busy-note" to the session with wake
    And wake-idle-sessions-on-peer-message: rel serve runs
    Then wake-idle-sessions-on-peer-message: rel serve launches nothing while the session is busy
    When wake-idle-sessions-on-peer-message: the Antigravity run state becomes "RUN_STATE_IDLE"
    Then wake-idle-sessions-on-peer-message: rel serve resumes agy with the text and logs a delivered outcome

  Scenario: rel serve logs a failed wake and tries again
    Given wake-idle-sessions-on-peer-message: an interactive claude session in the middle of a turn
    When wake-idle-sessions-on-peer-message: a peer sends "failing-note" to the session with wake
    And wake-idle-sessions-on-peer-message: the claude harness starts refusing to resume
    And wake-idle-sessions-on-peer-message: rel serve runs
    And wake-idle-sessions-on-peer-message: the claude turn ends
    Then wake-idle-sessions-on-peer-message: rel serve logs a failed outcome and keeps the message undelivered
    When wake-idle-sessions-on-peer-message: the claude harness accepts resumes again
    Then wake-idle-sessions-on-peer-message: rel serve tries again and delivers the message
