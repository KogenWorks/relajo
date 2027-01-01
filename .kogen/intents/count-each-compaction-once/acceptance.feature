Feature: Count each compaction once

  Scenario: One compaction is counted once
    Given count-each-compaction-once: a Claude Code session
    When count-each-compaction-once: a compaction runs and its pre-compaction event arrives 2 times
    Then count-each-compaction-once: the session shows a compaction count of 1
    And count-each-compaction-once: the stats show 1 compactions

  Scenario: Two separate compactions are counted twice
    Given count-each-compaction-once: a Claude Code session
    When count-each-compaction-once: a compaction runs and its pre-compaction event arrives 2 times
    And count-each-compaction-once: a compaction runs and its pre-compaction event arrives 2 times
    Then count-each-compaction-once: the session shows a compaction count of 2
    And count-each-compaction-once: the stats show 2 compactions
