# model: none — one control socket per host is decided per call, and the request has no ordering rules beyond reuse
# "Repeated remote host operations reuse an existing SSH control socket when available."
@ssh-mux
Feature: Reuse SSH ControlMaster connections

  Background:
    Given a sender machine with the remote host "studio" reachable over a control-socket aware ssh

  Scenario: Repeated remote host operations reuse an existing SSH control socket
    When the sender runs 3 fleet refreshes one after another
    Then the first ssh call opened a control socket
    And every later ssh call reused the existing control socket
    And all ssh calls used the same control socket

  Scenario: Simultaneous remote host operations share one control socket
    When the sender runs 4 fleet refreshes at the same time
    Then exactly one ssh call opened a control socket
    And all ssh calls used the same control socket
