Feature: Wake background runner immediately on job enqueue

  Scenario: A queued local job wakes the running background runner
    Given a background runner that polls only every 30 seconds
    When a local job is added
    Then the job finishes within 5 seconds

  # "Existing polling fallback still works if the wake socket is unavailable."
  Scenario: Polling still dispatches when no wake socket can be created
    Given a background runner whose database path is too long for a Unix socket
    When a local job is added
    Then the job finishes within 5 seconds
