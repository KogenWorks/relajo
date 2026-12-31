module job_wait {
  pure val JOBS = Set("a", "b")

  var ended: Set[str]
  var waitAny: bool
  var expired: bool
  var returned: bool
  var reported: Set[str]

  action init = all {
    ended' = Set(),
    nondet mode = Set(true, false).oneOf()
    waitAny' = mode,
    expired' = false,
    returned' = false,
    reported' = Set(),
  }

  pure def satisfied(anyMode: bool, done: Set[str]): bool =
    done == JOBS or (anyMode and done != Set())

  action end = {
    nondet job = JOBS.oneOf()
    all {
      ended' = ended.union(Set(job)),
      waitAny' = waitAny,
      expired' = expired,
      returned' = returned,
      reported' = reported,
    }
  }

  action expire = all {
    expired' = true,
    ended' = ended,
    waitAny' = waitAny,
    returned' = returned,
    reported' = reported,
  }

  action observe = all {
    not(returned),
    satisfied(waitAny, ended) or expired,
    returned' = true,
    reported' = ended,
    ended' = ended,
    waitAny' = waitAny,
    expired' = expired,
  }

  action step = any { end, expire, observe }

  // invariant: returnsOnlyWhenSatisfiedOrExpired
  val returnsOnlyWhenSatisfiedOrExpired = returned implies (satisfied(waitAny, reported) or expired)

  // invariant: reportsOnlyEndedJobs
  val reportsOnlyEndedJobs = reported.subseteq(ended)
}
