module listing_reads {
  var committed: int
  var pending: bool
  var seen: int

  action init = all {
    committed' = 0,
    pending' = false,
    seen' = 0,
  }

  action beginWrite = all {
    not(pending),
    pending' = true,
    committed' = committed,
    seen' = seen,
  }

  action commit = all {
    pending,
    pending' = false,
    committed' = committed + 1,
    seen' = seen,
  }

  action read = all {
    seen' = committed,
    committed' = committed,
    pending' = pending,
  }

  action step = any { beginWrite, commit, read }

  // invariant: readsSeeOnlyCommittedState
  val readsSeeOnlyCommittedState = seen <= committed
}
