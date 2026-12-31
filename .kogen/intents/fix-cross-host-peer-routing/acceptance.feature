# model: none — routing is one synchronous decision per send or job add, with no new state, ordering or concurrency
# "Local peer messaging and local job execution continue to work unchanged when no remote host is targeted."
@cross-host
Feature: Route cross-host peer messages by host alias

  Background:
    Given a local machine that configures the alias "studio" for a remote machine whose hostname is "remote-box.local"

  Scenario: A message with an attachment and wake reaches a remote session
    Given a claude session on the remote machine that the local machine knows by its remote hostname
    When I send that session a message with an attached file and the wake flag from the local machine
    Then the remote inbox lists that message as delivered
    And the attached file is on the remote machine with the same bytes
    And the remote session was resumed with the message
    And no harness ran on the local machine

  Scenario: A job needing a remote capability runs on the remote host
    Given the remote machine serves the capability "browser" and the local machine serves jobs too
    When I queue a job needing "browser" on the local machine
    Then the job runs on the remote machine and not on the local one
    And the local job list shows the job finished on host "studio"

  Scenario: Local messaging and local jobs stay local
    Given a claude session on the local machine
    And the local machine serves its own capability "build"
    When I send that local session a message with an attached file and the wake flag
    And I queue a job needing "build" on the local machine
    Then the local session was resumed with the message
    And the local job finishes on the local machine
    And nothing was sent over ssh
