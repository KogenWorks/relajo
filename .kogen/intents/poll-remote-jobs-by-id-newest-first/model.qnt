module pollRemoteJobs {
  pure val Limit = 2
  pure val Jobs = 1.to(4)

  var added: int
  var finished: Set[int]
  var observed: Set[int]

  pure def newestFirstPage(count: int): Set[int] =
    1.to(count).filter(job => job > count - Limit)

  action init = all {
    added' = 0,
    finished' = Set(),
    observed' = Set(),
  }

  action add = all {
    added < 4,
    added' = added + 1,
    finished' = finished,
    observed' = observed,
  }

  action finish = all {
    added > 0,
    nondet job = 1.to(added).oneOf()
    finished' = finished.union(Set(job)),
    added' = added,
    observed' = observed,
  }

  action poll = all {
    observed' = finished,
    added' = added,
    finished' = finished,
  }

  action step = any { add, finish, poll }

  // invariant: pollObservesOnlyFinishedJobs
  val pollObservesOnlyFinishedJobs = observed.subseteq(finished)

  // invariant: boundedPageHoldsNewestJob
  val boundedPageHoldsNewestJob = added > 0 implies newestFirstPage(added).contains(added)
}
