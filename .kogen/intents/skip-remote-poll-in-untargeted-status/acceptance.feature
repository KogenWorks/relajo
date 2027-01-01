Feature: Untargeted status answers from stored state

  Scenario: Only a targeted status call polls the remote host
    Given skip-remote-poll-in-untargeted-status: remote jobs "first" and "second" stored as running that their host now reports as finished
    When skip-remote-poll-in-untargeted-status: an agent calls relajo_status without a target
    Then skip-remote-poll-in-untargeted-status: the call did not use SSH
    And skip-remote-poll-in-untargeted-status: the reply shows job "first" as "running"
    And skip-remote-poll-in-untargeted-status: the reply shows job "second" as "running"
    When skip-remote-poll-in-untargeted-status: an agent calls relajo_status with the id of job "first"
    Then skip-remote-poll-in-untargeted-status: the call used SSH
    And skip-remote-poll-in-untargeted-status: the reply shows job "first" as "finished"
    When skip-remote-poll-in-untargeted-status: an agent calls relajo_status with ids holding job "second"
    Then skip-remote-poll-in-untargeted-status: the call used SSH
    And skip-remote-poll-in-untargeted-status: the reply shows job "second" as "finished"
    When skip-remote-poll-in-untargeted-status: an agent calls relajo_status without a target
    Then skip-remote-poll-in-untargeted-status: the call did not use SSH
    And skip-remote-poll-in-untargeted-status: the reply shows job "first" as "finished"
    And skip-remote-poll-in-untargeted-status: the reply shows job "second" as "finished"
