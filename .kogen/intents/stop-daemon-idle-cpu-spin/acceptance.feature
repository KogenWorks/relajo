Feature: Stop daemon idle CPU spin on large catalogs

  # "Preserve prompt pickup of newly queued jobs, parent wake notifications, idle pings for sessions with unfinished jobs, and stuck-worker detection."

  Scenario: Idle work stays bounded with 5,000 historical sessions and no running jobs
    Given a catalog with 5000 historical sessions and no running jobs
    When the daemon runs idle over many ticks
    Then the daemon uses little processor time

  Scenario: Queued jobs, parent wakes, idle pings and stuck workers still work
    Given a catalog with 5000 historical sessions and no running jobs
    And the daemon is running
    When a parent session queues a new job
    Then the job is dispatched promptly and the parent is woken
    When a session with an unfinished job becomes idle long enough
    Then that session receives an idle ping
    When a child worker of that session gets stuck
    Then the parent session receives one stuck notification
