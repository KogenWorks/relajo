Feature: Filter rel job list by status

  Scenario Outline: Only jobs with the requested status are listed
    Given job-list-status-filter-flag: a job store with 2 jobs in each status
    When job-list-status-filter-flag: I list jobs with "--status <status>"
    Then job-list-status-filter-flag: the listed jobs are exactly "job-<status>-2 job-<status>-1"

    Examples:
      | status      |
      | queued      |
      | running     |
      | finished    |
      | failed      |
      | unreachable |

  Scenario: The filter applies to JSON output
    Given job-list-status-filter-flag: a job store with 2 jobs in each status
    When job-list-status-filter-flag: I list jobs with "--json --status running"
    Then job-list-status-filter-flag: the JSON jobs are exactly "job-running-2 job-running-1"

  Scenario: The limit counts only jobs with the requested status
    Given job-list-status-filter-flag: a job store with 3 failed jobs older than 30 queued jobs
    When job-list-status-filter-flag: I list jobs with "--status failed"
    Then job-list-status-filter-flag: the listed jobs are exactly "job-failed-3 job-failed-2 job-failed-1"
    When job-list-status-filter-flag: I list jobs with "--status failed --limit 2"
    Then job-list-status-filter-flag: the listed jobs are exactly "job-failed-3 job-failed-2"
    And job-list-status-filter-flag: the output says "showing 2 of 3"

  Scenario: An unknown status is rejected
    Given job-list-status-filter-flag: a job store with 2 jobs in each status
    When job-list-status-filter-flag: I list jobs with "--status done"
    Then job-list-status-filter-flag: the command fails naming "done" and the statuses "queued running finished failed unreachable"

  Scenario: Remote jobs are filtered by their refreshed status with one host call
    Given job-list-status-filter-flag: 10 jobs stored as running on a remote host that reports them finished
    When job-list-status-filter-flag: I list jobs with "--status finished --limit 0"
    Then job-list-status-filter-flag: all 10 remote jobs are listed
    And job-list-status-filter-flag: the remote host was called at most 1 time
    When job-list-status-filter-flag: I list jobs with "--status running"
    Then job-list-status-filter-flag: the listed jobs are exactly ""
    Given job-list-status-filter-flag: 100 jobs stored as running on a remote host that reports them finished
    When job-list-status-filter-flag: I list jobs with "--status finished --limit 0"
    Then job-list-status-filter-flag: all 100 remote jobs are listed
    And job-list-status-filter-flag: the remote host was called at most 1 time
