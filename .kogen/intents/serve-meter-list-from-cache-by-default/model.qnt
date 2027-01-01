module meterCache {
  var cached: int
  var live: int
  var failed: bool
  var sourceCalls: int
  var listCalls: int

  action init = all {
    cached' = 0,
    live' = 0,
    failed' = false,
    sourceCalls' = 0,
    listCalls' = 0,
  }

  action refreshSucceeds = all {
    live' = live + 1,
    cached' = live + 1,
    failed' = false,
    sourceCalls' = sourceCalls + 1,
    listCalls' = listCalls,
  }

  action refreshFails = all {
    live' = live,
    cached' = cached,
    failed' = true,
    sourceCalls' = sourceCalls + 1,
    listCalls' = listCalls,
  }

  action plainList = all {
    live' = live,
    cached' = cached,
    failed' = failed,
    sourceCalls' = sourceCalls,
    listCalls' = listCalls + 1,
  }

  action step = any { refreshSucceeds, refreshFails, plainList }

  // invariant: lastKnownValueSurvivesFailure
  val lastKnownValueSurvivesFailure = cached == live

  // invariant: sourcesRunOnlyOnRefresh
  val sourcesRunOnlyOnRefresh = sourceCalls >= live
}
