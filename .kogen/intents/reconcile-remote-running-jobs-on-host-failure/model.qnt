module reconcile_remote_running_jobs {
  pure val TERMINAL = Set("finished", "failed")

  var hostUp: bool
  var remote: str
  var coordinator: str

  action init = all {
    hostUp' = true,
    remote' = "running",
    coordinator' = "running",
  }

  action hostDown = all { hostUp, hostUp' = false, remote' = remote, coordinator' = coordinator }

  action hostRecovers = all { not(hostUp), hostUp' = true, remote' = remote, coordinator' = coordinator }

  action remoteEnds(outcome: str): bool = all {
    remote == "running",
    remote' = outcome,
    hostUp' = hostUp,
    coordinator' = coordinator,
  }

  action poll = all {
    not(coordinator.in(TERMINAL)),
    coordinator' = if (hostUp) remote else "unreachable",
    hostUp' = hostUp,
    remote' = remote,
  }

  action step = {
    nondet outcome = TERMINAL.oneOf()
    any { hostDown, hostRecovers, remoteEnds(outcome), poll }
  }

  val endedOnlyWhenRemoteEnded = coordinator.in(TERMINAL) implies coordinator == remote
  val safety = endedOnlyWhenRemoteEnded

  run failedPollShowsUnreachableTest =
    init.then(hostDown).then(poll).expect(and { coordinator == "unreachable", safety })

  run recoveredHostReconcilesTest =
    init
      .then(hostDown)
      .then(poll)
      .then(remoteEnds("finished"))
      .then(hostRecovers)
      .then(poll)
      .expect(and { coordinator == "finished", safety })

  run recoveredHostStillRunningTest =
    init.then(hostDown).then(poll).then(hostRecovers).then(poll).expect(coordinator == "running")
}
// invariant: safety
