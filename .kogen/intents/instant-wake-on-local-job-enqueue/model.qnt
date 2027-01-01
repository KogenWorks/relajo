// invariant: noLostWake
// invariant: dispatchedAtMostOnce
module instantWake {
  pure val JOBS = Set("j1", "j2")

  var socketUp: bool
  var wakePending: bool
  var scanning: bool
  var seen: Set[str]
  var queued: Set[str]
  var added: Set[str]
  var dispatches: str -> int

  action init = all {
    nondet up = Set(true, false).oneOf()
    socketUp' = up,
    wakePending' = false,
    scanning' = false,
    seen' = Set(),
    queued' = Set(),
    added' = Set(),
    dispatches' = JOBS.mapBy(_ => 0),
  }

  action enqueue(j: str): bool = all {
    not(j.in(added)),
    added' = added.union(Set(j)),
    queued' = queued.union(Set(j)),
    wakePending' = (wakePending or socketUp),
    socketUp' = socketUp,
    scanning' = scanning,
    seen' = seen,
    dispatches' = dispatches,
  }

  action startScan(byWake: bool): bool = all {
    not(scanning),
    byWake implies wakePending,
    wakePending' = if (byWake) false else wakePending,
    scanning' = true,
    seen' = queued,
    socketUp' = socketUp,
    queued' = queued,
    added' = added,
    dispatches' = dispatches,
  }

  action finishScan = all {
    scanning,
    scanning' = false,
    queued' = queued.exclude(seen),
    dispatches' = JOBS.mapBy(j => dispatches.get(j) + (if (j.in(seen)) 1 else 0)),
    seen' = Set(),
    socketUp' = socketUp,
    wakePending' = wakePending,
    added' = added,
  }

  action step = {
    nondet j = JOBS.oneOf()
    nondet byWake = Set(true, false).oneOf()
    any {
      enqueue(j),
      startScan(byWake),
      finishScan,
    }
  }

  val noLostWake = socketUp implies queued.forall(j => wakePending or j.in(seen))
  val dispatchedAtMostOnce = JOBS.forall(j => dispatches.get(j) <= 1)

  run jobQueuedDuringAScanKeepsItsWakeTest =
    init
      .then(enqueue("j1"))
      .then(startScan(socketUp))
      .then(enqueue("j2"))
      .then(finishScan)
      .expect(and { queued == Set("j2"), wakePending == socketUp, noLostWake })

  run pollDispatchesWithoutASocketTest =
    init
      .then(enqueue("j1"))
      .then(startScan(false))
      .then(finishScan)
      .expect(and { queued == Set(), dispatches.get("j1") == 1 })
}
