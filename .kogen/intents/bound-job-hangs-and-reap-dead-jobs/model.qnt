module bound_jobs {
  pure val JOBS = Set("j1", "j2")

  var status: str -> str
  var alive: str -> bool
  var silent: str -> bool
  var runner: str

  action unchangedJobs = all { status' = status, alive' = alive, silent' = silent }

  action init = all {
    status' = JOBS.mapBy(_ => "queued"),
    alive' = JOBS.mapBy(_ => false),
    silent' = JOBS.mapBy(_ => false),
    runner' = "up",
  }

  action dispatch(j: str): bool = all {
    runner == "up",
    status.get(j) == "queued",
    status' = status.set(j, "running"),
    alive' = alive.set(j, true),
    silent' = silent,
    runner' = runner,
  }

  action goSilent(j: str): bool = all {
    alive.get(j),
    silent' = silent.set(j, true),
    status' = status,
    alive' = alive,
    runner' = runner,
  }

  action exit(j: str, outcome: str): bool = all {
    alive.get(j),
    alive' = alive.set(j, false),
    status' = if (runner == "down") status else status.set(j, outcome),
    silent' = silent,
    runner' = runner,
  }

  action hangGuard(j: str): bool = all {
    runner == "up",
    alive.get(j),
    silent.get(j),
    status' = status.set(j, "failed"),
    alive' = alive.set(j, false),
    silent' = silent,
    runner' = runner,
  }

  action crash = all {
    runner == "up",
    runner' = "down",
    unchangedJobs,
  }

  action start = all {
    runner != "up",
    status' = JOBS.mapBy(j => if (status.get(j) == "running" and not(alive.get(j))) "failed" else status.get(j)),
    alive' = alive,
    silent' = silent,
    runner' = "up",
  }

  action shutdown = all {
    runner == "up",
    status' = JOBS.mapBy(j => if (status.get(j) == "running") "failed" else status.get(j)),
    alive' = JOBS.mapBy(_ => false),
    silent' = silent,
    runner' = "stopped",
  }

  action step = {
    nondet j = JOBS.oneOf()
    nondet outcome = Set("finished", "failed").oneOf()
    any { dispatch(j), goSilent(j), exit(j, outcome), hangGuard(j), crash, start, shutdown }
  }

  // invariant: noDeadRunningJobWhileUp
  val noDeadRunningJobWhileUp =
    runner == "up" implies JOBS.forall(j => status.get(j) == "running" implies alive.get(j))

  // invariant: nothingRunsAfterShutdown
  val nothingRunsAfterShutdown =
    runner == "stopped" implies JOBS.forall(j => not(alive.get(j)) and status.get(j) != "running")

  val safety = and { noDeadRunningJobWhileUp, nothingRunsAfterShutdown }
}
