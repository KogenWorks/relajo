module daemonCadence {
  val checkInterval = 3
  val activeSession = "active_child"
  val historicalSession = "historical_child"
  val catalog = Set(activeSession, historicalSession)
  val activeSessions = Set(activeSession)

  var now: int
  var lastCheck: int
  var stuckSince: int
  var notified: int
  var inspected: Set[str]

  action init = all {
    now' = 0,
    lastCheck' = 0,
    stuckSince' = -1,
    notified' = 0,
    inspected' = Set(),
  }

  action tick = {
    val time = now + 1
    val due = time - lastCheck >= checkInterval
    all {
      now' = time,
      lastCheck' = if (due) time else lastCheck,
      inspected' = if (due) inspected.union(catalog.intersect(activeSessions)) else inspected,
      notified' = if (due and stuckSince >= 0 and notified == 0) 1 else notified,
      stuckSince' = stuckSince,
    }
  }

  action workerSticks = all {
    stuckSince == -1,
    stuckSince' = now,
    now' = now,
    lastCheck' = lastCheck,
    notified' = notified,
    inspected' = inspected,
  }

  action step = any { tick, workerSticks }

  // invariant: historical_sessions_are_never_inspected
  val historical_sessions_are_never_inspected = not(inspected.contains(historicalSession))

  // invariant: stuck_worker_is_notified_at_most_once
  val stuck_worker_is_notified_at_most_once = notified <= 1

  // invariant: stuck_worker_is_notified_within_one_interval
  val stuck_worker_is_notified_within_one_interval =
    stuckSince >= 0 and now - stuckSince >= checkInterval implies notified == 1
}
