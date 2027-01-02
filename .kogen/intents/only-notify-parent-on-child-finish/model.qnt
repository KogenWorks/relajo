module childNotification {
  var jobRunning: bool
  var sessionExited: bool
  var hasJob: bool
  var notices: int
  var earlyNotice: bool

  pure def terminal(bound: bool, running: bool, exited: bool): bool =
    if (bound) not(running) else exited

  action init = all {
    nondet bound = Set(true, false).oneOf()
    all {
      hasJob' = bound,
      jobRunning' = bound,
    },
    sessionExited' = false,
    notices' = 0,
    earlyNotice' = false,
  }

  action exitSession = all {
    sessionExited' = true,
    jobRunning' = jobRunning,
    hasJob' = hasJob,
    notices' = notices,
    earlyNotice' = earlyNotice,
  }

  action finishJob = all {
    hasJob,
    jobRunning,
    jobRunning' = false,
    sessionExited' = sessionExited,
    hasJob' = hasJob,
    notices' = notices,
    earlyNotice' = earlyNotice,
  }

  action pass = {
    val sends = terminal(hasJob, jobRunning, sessionExited) and notices == 0
    all {
      notices' = if (sends) notices + 1 else notices,
      earlyNotice' = (earlyNotice or (sends and hasJob and jobRunning)),
      jobRunning' = jobRunning,
      sessionExited' = sessionExited,
      hasJob' = hasJob,
    }
  }

  action step = any { exitSession, finishJob, pass }

  val neverWhileJobRuns = not(earlyNotice)
  val atMostOnce = notices <= 1
  val safety = neverWhileJobRuns and atMostOnce
}
