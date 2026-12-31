module failFast {
  pure val JOBS = Set("j1", "j2", "j3")
  pure val MAX_CONCURRENT = 1

  var status: str -> str
  var waitReason: str -> str
  var harnessAlive: str -> bool

  val running = JOBS.filter(j => status.get(j) == "running")

  action init = all {
    status' = JOBS.mapBy(_ => "queued"),
    waitReason' = JOBS.mapBy(_ => ""),
    harnessAlive' = JOBS.mapBy(_ => false),
  }

  action dispatch(j: str): bool = all {
    status.get(j) == "queued",
    if (running.size() < MAX_CONCURRENT) all {
      status' = status.set(j, "running"),
      waitReason' = waitReason.set(j, ""),
      harnessAlive' = harnessAlive.set(j, true),
    } else all {
      status' = status,
      waitReason' = waitReason.set(j, "capacity"),
      harnessAlive' = harnessAlive,
    },
  }

  action finish(j: str): bool = all {
    status.get(j) == "running",
    status' = status.set(j, "finished"),
    waitReason' = waitReason,
    harnessAlive' = harnessAlive.set(j, false),
  }

  action stop(j: str): bool = all {
    status.get(j).in(Set("queued", "running")),
    status' = status.set(j, "stopped"),
    waitReason' = waitReason,
    harnessAlive' = harnessAlive.set(j, false),
  }

  action step = {
    nondet j = JOBS.oneOf()
    any { dispatch(j), finish(j), stop(j) }
  }

  // invariant: withinCapacity
  val withinCapacity = running.size() <= MAX_CONCURRENT

  // invariant: endedJobsHaveNoHarness
  val endedJobsHaveNoHarness = JOBS.forall(j => harnessAlive.get(j) implies status.get(j) == "running")

  // invariant: runningJobsHaveNoWaitReason
  val runningJobsHaveNoWaitReason = JOBS.forall(j => status.get(j) == "running" implies waitReason.get(j) == "")
}
