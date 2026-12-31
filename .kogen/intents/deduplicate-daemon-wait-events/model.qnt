module waitEvents {
  pure val CAUSES = Set("quota", "disk", "memory")

  var status: str
  var cause: str
  var recordedCause: str
  var events: int
  var changes: int

  action init = all {
    status' = "queued",
    cause' = "quota",
    recordedCause' = "",
    events' = 0,
    changes' = 1,
  }

  action blockerChanges(newCause: str): bool = all {
    status == "queued",
    newCause != cause,
    cause == recordedCause,
    cause' = newCause,
    changes' = changes + 1,
    status' = status,
    recordedCause' = recordedCause,
    events' = events,
  }

  action blockedTick = all {
    status == "queued",
    recordedCause' = cause,
    events' = if (cause == recordedCause) events else events + 1,
    status' = status,
    cause' = cause,
    changes' = changes,
  }

  action unblockedTick = all {
    status == "queued",
    cause == recordedCause,
    status' = "running",
    cause' = cause,
    recordedCause' = recordedCause,
    events' = events,
    changes' = changes,
  }

  action running = all {
    status == "running",
    status' = status,
    cause' = cause,
    recordedCause' = recordedCause,
    events' = events,
    changes' = changes,
  }

  action step = any {
    nondet newCause = CAUSES.oneOf()
    blockerChanges(newCause),
    blockedTick,
    unblockedTick,
    running,
  }

  // invariant: oneEventPerWaitReasonChange
  val oneEventPerWaitReasonChange =
    events == (if (cause == recordedCause) changes else changes - 1)
}
