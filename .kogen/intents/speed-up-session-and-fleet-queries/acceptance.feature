Feature: Speed up session and fleet queries

  Scenario: Listing calls answer from the store without searching or reading inactive transcripts
    Given a store with inactive sessions whose recorded transcripts cannot be read
    And an inactive session without a recorded transcript that has a transcript file on disk
    When I list sessions and take the fleet snapshot
    Then both listing calls answer rapidly
    And the listing shows the unrecorded session from stored state only
    And no transcript path was added to the store

  Scenario: Frequent queries use secondary indexes
    Given a store created by rel
    Then every frequent session, job and message query uses a secondary index

  Scenario: Reads do not wait for an unrelated write transaction
    Given a store created by rel
    When another process holds an uncommitted write transaction
    Then listing sessions and the local fleet answer rapidly with the committed state

  Scenario: Session state, metadata and fleet counts stay accurate
    Given a store with an active worker, a finished rel session and an aliased inactive session
    When I list sessions and take the fleet snapshot
    Then the listing reports their current state and metadata
    And the fleet snapshot reports the running job count and session states

  # Unchanged behaviour: "Session metadata, state, and fleet counts remain accurate and match existing output schemas."
