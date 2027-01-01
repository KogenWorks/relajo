module boot_recovery {
  var bootedSince: bool
  var processAlive: bool
  var job: str
  var session: str
  var walDirty: bool
  var daemonUp: bool

  action init = all {
    bootedSince' = false,
    processAlive' = true,
    job' = "running",
    session' = "working",
    walDirty' = true,
    daemonUp' = false,
  }

  action reboot = all {
    bootedSince' = true,
    processAlive' = false,
    job' = job,
    session' = session,
    walDirty' = walDirty,
    daemonUp' = false,
  }

  action crash = all {
    bootedSince' = bootedSince,
    processAlive' = false,
    job' = job,
    session' = session,
    walDirty' = true,
    daemonUp' = false,
  }

  action start = all {
    not(daemonUp),
    job' = if (job == "running" and (bootedSince or not(processAlive))) "failed" else job,
    session' = if (processAlive) session else "idle",
    walDirty' = false,
    daemonUp' = true,
    bootedSince' = bootedSince,
    processAlive' = processAlive,
  }

  action step = any {
    reboot,
    crash,
    start,
  }

  val recoveredJob = (daemonUp and bootedSince) implies job != "running"
  val noDeadWorkingSession = (daemonUp and not(processAlive)) implies session != "working"
  val checkpointed = daemonUp implies not(walDirty)
  val liveSessionKept = processAlive implies session == "working"

  run rebootThenStartTest =
    init.then(reboot).then(start).expect(and { job == "failed", session == "idle", not(walDirty) })
}

// invariant: recoveredJob
// invariant: noDeadWorkingSession
// invariant: checkpointed
// invariant: liveSessionKept
