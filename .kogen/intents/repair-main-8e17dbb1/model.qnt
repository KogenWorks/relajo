module schemaUpgrade {
  pure val current = 6
  pure val parts = 3

  var version: int
  var committed: int
  var pending: int
  var writing: bool
  var commits: int

  action init = all {
    version' = 0,
    committed' = 0,
    pending' = 0,
    writing' = false,
    commits' = 0,
  }

  action begin = all {
    not(writing),
    version < current,
    writing' = true,
    pending' = committed,
    version' = version,
    committed' = committed,
    commits' = commits,
  }

  action change = all {
    writing,
    pending < parts,
    pending' = pending + 1,
    version' = version,
    committed' = committed,
    writing' = writing,
    commits' = commits,
  }

  action commit = all {
    writing,
    pending == parts,
    version' = current,
    committed' = pending,
    writing' = false,
    pending' = 0,
    commits' = commits + 1,
  }

  action crash = all {
    writing,
    writing' = false,
    pending' = 0,
    version' = version,
    committed' = committed,
    commits' = commits,
  }

  action leftAlone = all {
    version == current,
    version' = version,
    committed' = committed,
    pending' = pending,
    writing' = writing,
    commits' = commits,
  }

  action step = any { begin, change, commit, crash, leftAlone }

  // invariant: allOrNothing
  val allOrNothing =
    (version == 0 and committed == 0) or (version == current and committed == parts)

  // invariant: committedAtMostOnce
  val committedAtMostOnce = commits <= 1

  run upgradeTest =
    init.then(begin).then(change).then(crash)
      .then(begin).then(change).then(change).then(change).then(commit)
      .then(leftAlone)
      .expect(allOrNothing and committedAtMostOnce and version == current)
}
