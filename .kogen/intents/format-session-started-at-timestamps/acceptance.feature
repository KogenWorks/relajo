Feature: Readable session start times

  This feature prints session start times as RFC3339 timestamps.

  Scenario: session list and show print started_at as RFC3339 in UTC
    Given format-session-started-at-timestamps: a workstation in time zone "Asia/Kolkata"
    And format-session-started-at-timestamps: a session "sess-dated" whose transcript starts at "2026-03-04T05:06:07Z"
    And format-session-started-at-timestamps: a session "sess-undated" with no transcript
    When format-session-started-at-timestamps: the workstation reads the sessions
    Then format-session-started-at-timestamps: every text listing shows "started_at=2026-03-04T05:06:07Z" for "sess-dated"
    And format-session-started-at-timestamps: the JSON list and sessions show give "sess-dated" the started_at string "2026-03-04T05:06:07Z"
    And format-session-started-at-timestamps: no listing or show output has started_at for "sess-undated"
    And format-session-started-at-timestamps: sessions export keeps "sess-dated" started_at as the number 1772600767

  Scenario: relajo_status still reads a session owned by another host
    Given format-session-started-at-timestamps: a workstation with the remote host "studio"
    And format-session-started-at-timestamps: "studio" has a session "sess-remote" whose transcript starts at "2026-03-04T05:06:07Z"
    When format-session-started-at-timestamps: relajo_status on the workstation is asked for "sess-remote"
    Then format-session-started-at-timestamps: sessions show on "studio" gives "sess-remote" the started_at string "2026-03-04T05:06:07Z"
    And format-session-started-at-timestamps: relajo_status describes "sess-remote" as a claude session
