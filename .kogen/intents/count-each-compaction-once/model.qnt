module compactionCount {
  var compacting: bool
  var finished: int
  var counted: int

  action init = all {
    compacting' = false,
    finished' = 0,
    counted' = 0,
  }

  action preCompact = all {
    compacting' = true,
    counted' = if (compacting) counted else counted + 1,
    finished' = finished,
  }

  action postCompact = all {
    compacting,
    compacting' = false,
    finished' = finished + 1,
    counted' = counted,
  }

  action step = any {
    preCompact,
    postCompact,
  }

  // invariant: countedOncePerCompaction
  val countedOncePerCompaction = counted == finished + (if (compacting) 1 else 0)

  run repeatedEventsCountTwoCompactionsTest =
    init
      .then(preCompact)
      .then(preCompact)
      .then(postCompact)
      .then(preCompact)
      .then(preCompact)
      .then(postCompact)
      .expect(counted == 2)
}
