Feature: Route and sync agents across hosts cleanly

  Scenario: Cross-host calls multiplex one SSH connection and leave no socket after cleanup
    Given a routing setup where the peer "beta" owns a session
    When the local machine inspects that session several times
    Then every ssh call asked for the same bounded multiplexed connection
    And stopping the local rel service leaves no control socket behind

  Scenario: Session export and sync carry only what changed since a timestamp
    Given a routing setup where the peer "beta" owns a session
    Then export since a time returns no rows until something changes, then only the changed rows
    And full export still returns every session
    And a repeated sync with the peer "beta" transfers only newer rows

  Scenario: An unknown session is found on a peer once and then routed directly
    Given a routing setup where the peer "beta" owns a session
    When the local machine checks that unknown session and then messages and shows it
    Then only the first lookup probed the peers
    And a session that exists nowhere is reported as not found
    And with an unreachable peer a missing session is reported as unreachable

  Scenario: A remote worker is reachable by its job id and by its session id
    Given a routing setup with a worker harness on the peer "beta" that makes up its own session id
    When a worker is dispatched to "beta" and runs there
    Then the job status of "beta" shows the session id linked to the job
    And checking and messaging by job id or session id reach "beta"
    And the status tool on the local machine reports the linked session id

# model: model.qnt
