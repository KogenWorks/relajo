Feature: Count Antigravity checkpoint compactions

  # every Acceptance line runs below; turn count N is 3

  Scenario: A scanned session with one checkpoint compaction
    Given count-antigravity-checkpoint-compactions: an Antigravity transcript with 3 user messages and 1 checkpoint
    When count-antigravity-checkpoint-compactions: the sessions are scanned
    Then count-antigravity-checkpoint-compactions: the session shows a compaction count of 1
    And count-antigravity-checkpoint-compactions: the stats show 1 compactions
    And count-antigravity-checkpoint-compactions: the session shows a turn count of 3

  Scenario: A hooked session counts its checkpoint and each turn once
    Given count-antigravity-checkpoint-compactions: an Antigravity transcript with 3 user messages and 1 checkpoint
    When count-antigravity-checkpoint-compactions: the hooks run for every model invocation and turn end
    Then count-antigravity-checkpoint-compactions: the session shows a compaction count of 1
    And count-antigravity-checkpoint-compactions: the stats show 1 compactions
    And count-antigravity-checkpoint-compactions: the session shows a turn count of 3
