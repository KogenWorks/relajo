module decoupled_polling {
  var pollRunning: bool
  var quota: int
  var queued: int
  var dispatched: int
  var ticks: int
  var waitState: int
  var events: int
  var changes: int

  action init = all {
    pollRunning' = false,
    quota' = 1,
    queued' = 0,
    dispatched' = 0,
    ticks' = 0,
    waitState' = 0,
    events' = 0,
    changes' = 0,
  }

  action startPoll = all {
    not(pollRunning),
    pollRunning' = true,
    quota' = quota, queued' = queued, dispatched' = dispatched, ticks' = ticks,
    waitState' = waitState, events' = events, changes' = changes,
  }

  action finishPoll = {
    nondet reading = oneOf(Set(0, 1, 2))
    all {
      pollRunning,
      pollRunning' = false,
      quota' = reading,
      queued' = queued, dispatched' = dispatched, ticks' = ticks,
      waitState' = waitState, events' = events, changes' = changes,
    }
  }

  action enqueue = all {
    queued' = queued + 1,
    pollRunning' = pollRunning, quota' = quota, dispatched' = dispatched, ticks' = ticks,
    waitState' = waitState, events' = events, changes' = changes,
  }

  action tickDispatch = all {
    queued > 0,
    quota == 0,
    queued' = queued - 1,
    dispatched' = dispatched + 1,
    waitState' = 0,
    ticks' = ticks + 1,
    pollRunning' = pollRunning, quota' = quota, events' = events, changes' = changes,
  }

  action tickWait = all {
    queued > 0,
    quota > 0,
    waitState' = quota,
    events' = if (waitState == quota) events else events + 1,
    changes' = if (waitState == quota) changes else changes + 1,
    ticks' = ticks + 1,
    pollRunning' = pollRunning, quota' = quota, queued' = queued, dispatched' = dispatched,
  }

  action step = any {
    startPoll,
    finishPoll,
    enqueue,
    tickDispatch,
    tickWait,
  }

  // invariant: oneEventPerWaitStateChange
  val oneEventPerWaitStateChange = events == changes and events <= ticks

  // invariant: dispatchCountedPerTick
  val dispatchCountedPerTick = dispatched <= ticks
}
