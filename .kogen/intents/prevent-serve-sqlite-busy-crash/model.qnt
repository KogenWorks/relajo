module serve_sqlite_busy {
  // invariant: safety

  pure val JOBS = Set("j1", "j2", "j3", "j4")

  var running: Set[str]
  var pendingWrites: Set[str]
  var persisted: Set[str]
  var lockHeld: bool
  var daemonAlive: bool
  var busyCrash: bool
  var reaped: Set[str]
  var restarted: bool

  action init = all {
    running' = JOBS,
    pendingWrites' = Set(),
    persisted' = Set(),
    lockHeld' = false,
    daemonAlive' = true,
    busyCrash' = false,
    reaped' = Set(),
    restarted' = false,
  }

  action acquireExternalLock = all {
    not(lockHeld),
    daemonAlive,
    running' = running,
    pendingWrites' = pendingWrites,
    persisted' = persisted,
    lockHeld' = true,
    daemonAlive' = daemonAlive,
    busyCrash' = busyCrash,
    reaped' = reaped,
    restarted' = restarted,
  }

  action releaseExternalLock = all {
    lockHeld,
    running' = running,
    pendingWrites' = pendingWrites,
    persisted' = persisted,
    lockHeld' = false,
    daemonAlive' = daemonAlive,
    busyCrash' = busyCrash,
    reaped' = reaped,
    restarted' = restarted,
  }

  action jobFinishes = {
    nondet j = JOBS.oneOf()
    all {
      j.in(running),
      daemonAlive,
      running' = running.exclude(Set(j)),
      pendingWrites' = pendingWrites.union(Set(j)),
      persisted' = persisted,
      lockHeld' = lockHeld,
      daemonAlive' = daemonAlive,
      busyCrash' = busyCrash,
      reaped' = reaped,
      restarted' = restarted,
    }
  }

  action persistJobWrite = {
    nondet j = JOBS.oneOf()
    all {
      j.in(pendingWrites),
      not(lockHeld),
      daemonAlive,
      running' = running,
      pendingWrites' = pendingWrites.exclude(Set(j)),
      persisted' = persisted.union(Set(j)),
      lockHeld' = false,
      daemonAlive' = daemonAlive,
      busyCrash' = busyCrash,
      reaped' = reaped,
      restarted' = restarted,
    }
  }

  action retryOnBusy = {
    nondet j = JOBS.oneOf()
    all {
      j.in(pendingWrites),
      lockHeld,
      daemonAlive,
      running' = running,
      pendingWrites' = pendingWrites,
      persisted' = persisted,
      lockHeld' = lockHeld,
      daemonAlive' = true,
      busyCrash' = false,
      reaped' = reaped,
      restarted' = false,
    }
  }

  action step = any {
    acquireExternalLock,
    releaseExternalLock,
    jobFinishes,
    persistJobWrite,
    retryOnBusy,
  }

  val safety = and {
    daemonAlive,
    not(busyCrash),
    not(restarted),
    reaped == Set(),
    running.intersect(persisted) == Set(),
    pendingWrites.intersect(persisted) == Set(),
    running.union(pendingWrites).union(persisted) == JOBS,
  }
}
