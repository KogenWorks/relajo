module model {
  var harnessRunning: bool
  var clientAttached: bool
  var harnessCount: int

  action init = all {
    harnessRunning' = false,
    clientAttached' = false,
    harnessCount' = 0,
  }

  action openOrResume = all {
    not(clientAttached),
    harnessRunning' = true,
    clientAttached' = true,
    harnessCount' = if (harnessRunning) harnessCount else 1,
  }

  action dropConnection = all {
    clientAttached,
    clientAttached' = false,
    harnessRunning' = harnessRunning,
    harnessCount' = harnessCount,
  }

  action harnessExits = all {
    harnessRunning,
    harnessRunning' = false,
    clientAttached' = false,
    harnessCount' = 0,
  }

  action step = any {
    openOrResume,
    dropConnection,
    harnessExits,
  }

  // invariant: oneHarnessPerSession
  val oneHarnessPerSession = harnessCount == (if (harnessRunning) 1 else 0)

  // invariant: attachedOnlyToRunningHarness
  val attachedOnlyToRunningHarness = clientAttached implies harnessRunning

  run dropThenResumeKeepsOneHarnessTest =
    init
      .then(openOrResume)
      .then(dropConnection)
      .expect(harnessRunning)
      .then(openOrResume)
      .expect(harnessCount == 1 and clientAttached)
}
