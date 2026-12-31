module dispatch {
  type Status = Absent | Queued | Running | Done

  val JOBS = Set(1, 2)

  var status: int -> Status
  var daemon: bool
  var executors: Set[int]
  var starts: int -> int

  action init = all {
    status' = JOBS.mapBy(_ => Absent),
    daemon' = false,
    executors' = Set(),
    starts' = JOBS.mapBy(_ => 0),
  }

  action spawn(job: int): bool = all {
    status.get(job) == Absent,
    status' = status.set(job, Queued),
    executors' = if (daemon) executors else executors.union(Set(job)),
    daemon' = daemon,
    starts' = starts,
  }

  action daemonStarts = all {
    daemon' = true,
    status' = status,
    executors' = executors,
    starts' = starts,
  }

  action claim(job: int): bool = all {
    status.get(job) == Queued,
    or { daemon, executors.contains(job) },
    status' = status.set(job, Running),
    starts' = starts.setBy(job, n => n + 1),
    daemon' = daemon,
    executors' = executors,
  }

  action finish(job: int): bool = all {
    status.get(job) == Running,
    status' = status.set(job, Done),
    executors' = executors.exclude(Set(job)),
    daemon' = daemon,
    starts' = starts,
  }

  action step = {
    nondet job = JOBS.oneOf()
    any { spawn(job), daemonStarts, claim(job), finish(job) }
  }

  // invariant: startedAtMostOnce
  val startedAtMostOnce = JOBS.forall(job => starts.get(job) <= 1)

  // invariant: queuedJobAlwaysHasAnExecutor
  val queuedJobAlwaysHasAnExecutor =
    JOBS.forall(job => status.get(job) == Queued implies or { daemon, executors.contains(job) })
}
