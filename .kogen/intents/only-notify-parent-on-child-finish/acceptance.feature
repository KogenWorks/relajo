Feature: A parent hears about a child once, when the child has finished

  Scenario: A running child job sends nothing and reports once when it finishes
    Given only-notify-parent-on-child-finish: a child job whose session is summarized 3 times while it runs and which exits with code 0
    When only-notify-parent-on-child-finish: the job runs to its end
    Then only-notify-parent-on-child-finish: the parent had no child_summary while the job was running
    And only-notify-parent-on-child-finish: no pass while the job was running marked the child accomplished
    And only-notify-parent-on-child-finish: the parent has exactly one child_summary with outcome=accomplished
    And only-notify-parent-on-child-finish: after 2 more summarizer passes the parent still has exactly one child_summary

  Scenario: A child job that fails also reports to its parent once
    Given only-notify-parent-on-child-finish: a child job whose session is summarized 2 times while it runs and which exits with code 3
    When only-notify-parent-on-child-finish: the job runs to its end
    Then only-notify-parent-on-child-finish: the parent had no child_summary while the job was running
    And only-notify-parent-on-child-finish: the parent has exactly one child_summary
    And only-notify-parent-on-child-finish: after 2 more summarizer passes the parent still has exactly one child_summary

  Scenario: A child without a job reports only after its session exits
    Given only-notify-parent-on-child-finish: an idle child session that has no job and has not exited
    When only-notify-parent-on-child-finish: it is summarized 2 times
    Then only-notify-parent-on-child-finish: the parent has no child_summary and the child is not marked accomplished
    When only-notify-parent-on-child-finish: the child session exits and is summarized 2 times
    Then only-notify-parent-on-child-finish: the parent has exactly one child_summary with outcome=accomplished
