module concurrent_mcp_and_wait {
  pure val CALLS = Set("slow", "fast")

  var inFlight: Set[str]
  var completed: Set[str]
  var timedOut: Set[str]
  var writerBusy: bool
  var responsesWritten: Set[str]
  var jobEnded: bool
  var waitReturned: bool
  var waitReaped: bool
  var waitPolledRemote: bool

  action init = all {
    inFlight' = Set(),
    completed' = Set(),
    timedOut' = Set(),
    writerBusy' = false,
    responsesWritten' = Set(),
    jobEnded' = false,
    waitReturned' = false,
    waitReaped' = false,
    waitPolledRemote' = false,
  }

  action startCall = {
    nondet c = CALLS.oneOf()
    all {
      not(c.in(inFlight)),
      not(c.in(completed)),
      not(c.in(timedOut)),
      inFlight' = inFlight.union(Set(c)),
      completed' = completed,
      timedOut' = timedOut,
      writerBusy' = writerBusy,
      responsesWritten' = responsesWritten,
      jobEnded' = jobEnded,
      waitReturned' = waitReturned,
      waitReaped' = waitReaped,
      waitPolledRemote' = waitPolledRemote,
    }
  }

  action completeCall = {
    nondet c = CALLS.oneOf()
    all {
      c.in(inFlight),
      not(writerBusy),
      inFlight' = inFlight.exclude(Set(c)),
      completed' = completed.union(Set(c)),
      timedOut' = timedOut,
      writerBusy' = false,
      responsesWritten' = responsesWritten.union(Set(c)),
      jobEnded' = jobEnded,
      waitReturned' = waitReturned,
      waitReaped' = waitReaped,
      waitPolledRemote' = waitPolledRemote,
    }
  }

  action timeoutCall = {
    nondet c = CALLS.oneOf()
    all {
      c.in(inFlight),
      not(writerBusy),
      inFlight' = inFlight.exclude(Set(c)),
      completed' = completed,
      timedOut' = timedOut.union(Set(c)),
      writerBusy' = false,
      responsesWritten' = responsesWritten.union(Set(c)),
      jobEnded' = jobEnded,
      waitReturned' = waitReturned,
      waitReaped' = waitReaped,
      waitPolledRemote' = waitPolledRemote,
    }
  }

  action finishJob = all {
    not(jobEnded),
    jobEnded' = true,
    inFlight' = inFlight,
    completed' = completed,
    timedOut' = timedOut,
    writerBusy' = writerBusy,
    responsesWritten' = responsesWritten,
    waitReturned' = waitReturned,
    waitReaped' = waitReaped,
    waitPolledRemote' = waitPolledRemote,
  }

  action wakeupWait = all {
    jobEnded,
    not(waitReturned),
    waitReturned' = true,
    inFlight' = inFlight,
    completed' = completed,
    timedOut' = timedOut,
    writerBusy' = writerBusy,
    responsesWritten' = responsesWritten,
    jobEnded' = jobEnded,
    waitReaped' = waitReaped,
    waitPolledRemote' = waitPolledRemote,
  }

  action step = any {
    startCall,
    completeCall,
    timeoutCall,
    finishJob,
    wakeupWait,
  }

  // invariant: completedAndTimedOutDisjoint
  val completedAndTimedOutDisjoint = completed.intersect(timedOut) == Set()

  // invariant: waitNeverReapsOrPollsRemote
  val waitNeverReapsOrPollsRemote = not(waitReaped) and not(waitPolledRemote)

  // invariant: waitReturnsOnlyAfterJobEnds
  val waitReturnsOnlyAfterJobEnds = waitReturned implies jobEnded
}
