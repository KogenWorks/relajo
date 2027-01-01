# model: none — listing is a read-only view with no state transitions or concurrency
Feature: Bound message list default output

  Scenario: Default message list shows recent short previews within 1500 bytes
    Given bounded message list: a session that received 30 long messages
    When bounded message list: I list messages with no flags
    Then bounded message list: the output is at most 1500 bytes
    And bounded message list: message 30 is previewed without its ending
    And bounded message list: message 1 is not listed

  Scenario: Full and limit return complete message bodies
    Given bounded message list: a session that received 30 long messages
    When bounded message list: I list messages with "--full"
    Then bounded message list: messages 1 to 30 have complete bodies
    When bounded message list: I list messages with "--limit 3"
    Then bounded message list: messages 28 to 30 have complete bodies
    And bounded message list: message 27 is not listed
