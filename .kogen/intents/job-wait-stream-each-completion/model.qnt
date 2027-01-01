module jobWaitStream {
  pure val JOBS = Set(1, 2, 3)

  var ended: Set[int]
  var reported: List[int]
  var exited: bool

  action init = all {
    ended' = Set(),
    reported' = List(),
    exited' = false,
  }

  val printed = reported.indices().map(i => reported[i])

  action finish(job: int): bool = all {
    not(ended.contains(job)),
    ended' = ended.union(Set(job)),
    reported' = reported,
    exited' = exited,
  }

  action report(job: int): bool = all {
    not(exited),
    ended.contains(job),
    not(printed.contains(job)),
    reported' = reported.append(job),
    ended' = ended,
    exited' = exited,
  }

  action exit = all {
    not(exited),
    printed == JOBS,
    exited' = true,
    ended' = ended,
    reported' = reported,
  }

  action idle = all {
    exited,
    ended' = ended,
    reported' = reported,
    exited' = exited,
  }

  action step = any {
    nondet job = JOBS.oneOf()
    finish(job),
    nondet job = JOBS.oneOf()
    report(job),
    exit,
    idle,
  }

  // invariant: onlyEndedJobsAreReported
  val onlyEndedJobsAreReported = printed.subseteq(ended)
  // invariant: eachJobIsReportedOnce
  val eachJobIsReportedOnce = reported.length() == printed.size()
  // invariant: exitsOnlyAfterAllJobsEnded
  val exitsOnlyAfterAllJobsEnded = exited implies and {
    ended == JOBS,
    printed == JOBS,
  }

  run firstResultPrecedesSlowestEndTest =
    init
      .then(finish(1))
      .then(report(1))
      .expect(and { printed == Set(1), not(ended.contains(3)), not(exited) })
      .then(finish(2))
      .then(report(2))
      .then(finish(3))
      .then(report(3))
      .then(exit)
      .expect(exited)
}
