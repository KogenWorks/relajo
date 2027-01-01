Feature: Session handoffs

  Scenario: A message with a then-notify session opens a handoff
    Given a target session
    When a peer message is sent to it with a session to notify afterwards
    Then an open handoff is recorded

  Scenario: Completing a handoff notifies the waiting session
    Given an open handoff
    When it is completed with a proof
    Then the session to notify receives a "handoff_done" message
    And the handoff is done

  Scenario: A reply from the receiver completes the handoff
    Given an open handoff
    When the receiver sends a message back to the requester
    Then the requester is woken with that reply
    And the handoff is done with the reply as its result message

  Scenario: A handoff completes once
    Given a handoff that is done
    When it is completed again
    Then the completion is refused

  Scenario: A message follows a superseded session to its continuation
    Given a session that was superseded by a fresh session
    When a message is sent to the old session
    Then the message is addressed to the fresh session

  Scenario: A hook delivers a pending message once
    Given a session with an undelivered message that does not need the owner
    When two hooks of that session ask for messages
    Then only the first one receives the message

  Scenario: rel serve wakes a deferred message once the session is idle
    Given a message sent with wake to a session that is busy
    When the session becomes idle while rel serve runs
    Then rel serve wakes the session
    And the message is delivered
