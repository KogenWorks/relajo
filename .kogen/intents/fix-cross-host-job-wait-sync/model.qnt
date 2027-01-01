module cross_host_job_wait_sync {
  var localStatus: str
  var remoteStatus: str
  var waitReturned: bool
  var listObserved: str
  var hostConfigured: bool
  var waitReaped: bool

  action init = all {
    localStatus' = "none",
    remoteStatus' = "none",
    waitReturned' = false,
    listObserved' = "none",
    hostConfigured' = true,
    waitReaped' = false,
  }

  action dispatchRemote = all {
    localStatus == "none",
    remoteStatus == "none",
    hostConfigured,
    localStatus' = "queued",
    remoteStatus' = "queued",
    waitReturned' = false,
    listObserved' = "queued",
    hostConfigured' = hostConfigured,
    waitReaped' = false,
  }

  action remoteStart = all {
    remoteStatus == "queued",
    remoteStatus' = "running",
    localStatus' = localStatus,
    waitReturned' = waitReturned,
    listObserved' = listObserved,
    hostConfigured' = hostConfigured,
    waitReaped' = waitReaped,
  }

  action remoteFinish = all {
    remoteStatus == "running",
    remoteStatus' = "finished",
    localStatus' = localStatus,
    waitReturned' = waitReturned,
    listObserved' = listObserved,
    hostConfigured' = hostConfigured,
    waitReaped' = waitReaped,
  }

  action remoteFail = all {
    remoteStatus == "running",
    remoteStatus' = "failed",
    localStatus' = localStatus,
    waitReturned' = waitReturned,
    listObserved' = listObserved,
    hostConfigured' = hostConfigured,
    waitReaped' = waitReaped,
  }

  action syncFromRemote = all {
    hostConfigured,
    localStatus == "queued" or localStatus == "running",
    remoteStatus != localStatus,
    localStatus' = remoteStatus,
    remoteStatus' = remoteStatus,
    waitReturned' = waitReturned,
    listObserved' = remoteStatus,
    hostConfigured' = hostConfigured,
    waitReaped' = false,
  }

  action waitExit = all {
    not(waitReturned),
    localStatus == "finished" or localStatus == "failed",
    waitReturned' = true,
    localStatus' = localStatus,
    remoteStatus' = remoteStatus,
    listObserved' = listObserved,
    hostConfigured' = hostConfigured,
    waitReaped' = false,
  }

  action listSync = all {
    hostConfigured,
    localStatus == "queued" or localStatus == "running",
    remoteStatus != "none",
    localStatus' = remoteStatus,
    listObserved' = remoteStatus,
    remoteStatus' = remoteStatus,
    waitReturned' = waitReturned,
    hostConfigured' = hostConfigured,
    waitReaped' = waitReaped,
  }

  action step = any {
    dispatchRemote,
    remoteStart,
    remoteFinish,
    remoteFail,
    syncFromRemote,
    waitExit,
    listSync,
  }

  // invariant: waitOnlyExitsAfterRemoteTerminal
  val waitOnlyExitsAfterRemoteTerminal =
    waitReturned implies (remoteStatus == "finished" or remoteStatus == "failed")

  // invariant: localTerminalMatchesRemote
  val localTerminalMatchesRemote =
    (localStatus == "finished" or localStatus == "failed") implies (localStatus == remoteStatus)

  // invariant: waitNeverReaps
  val waitNeverReaps = not(waitReaped)

  val safety = all {
    waitOnlyExitsAfterRemoteTerminal,
    localTerminalMatchesRemote,
    waitNeverReaps,
  }
}
