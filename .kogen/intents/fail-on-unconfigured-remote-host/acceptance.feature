# model: none — the target host is checked by one synchronous decision per send, with no new state, ordering or concurrency
# "Sending a peer message to a session on the local host or a configured remote host continues to succeed as before."
@unconfigured-host
Feature: Fail when messaging an unconfigured remote host

  Background:
    Given a sender machine whose only configured remote host "studio" has the hostname "studio-box.local"

  Scenario: A session on an unconfigured host is rejected and nothing is queued
    Given the sender knows a session recorded on the host "stranger-box.local"
    When the sender sends that session a peer message
    Then the send exits with a non-zero status
    And the send reports that the host "stranger-box.local" is not configured
    And the sender has no queued message for that session
    And nothing was forwarded to the remote host

  Scenario: A session on the local host still receives messages
    Given the sender knows a session of its own
    When the sender sends that session a peer message
    Then the send succeeds and the sender lists the message for that session
    And nothing was forwarded to the remote host

  Scenario Outline: A session on a configured remote host still receives messages
    Given the remote host has a session that the sender records on the host "<recorded>"
    When the sender sends that session a peer message
    Then the send succeeds and the sender lists the message for that session
    And the remote host lists the message for that session

    Examples:
      | recorded         |
      | studio           |
      | studio-box.local |
