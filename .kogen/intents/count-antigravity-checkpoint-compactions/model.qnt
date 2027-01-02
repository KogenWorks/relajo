module antigravityCounts {
  var messages: int
  var checkpoints: int
  var turnCount: int
  var compactionCount: int

  action init = all {
    messages' = 0,
    checkpoints' = 0,
    turnCount' = 0,
    compactionCount' = 0,
  }

  action userMessage = all {
    messages' = messages + 1,
    checkpoints' = checkpoints,
    turnCount' = turnCount,
    compactionCount' = compactionCount,
  }

  action checkpoint = all {
    messages' = messages,
    checkpoints' = checkpoints + 1,
    turnCount' = turnCount,
    compactionCount' = compactionCount,
  }

  action hook = all {
    messages' = messages,
    checkpoints' = checkpoints,
    turnCount' = messages,
    compactionCount' = checkpoints,
  }

  action step = any {
    userMessage,
    checkpoint,
    hook,
  }

  // invariant: neverCountedTwice
  val neverCountedTwice = turnCount <= messages and compactionCount <= checkpoints

  run repeatedHooksCountOnceTest =
    init
      .then(userMessage)
      .then(hook)
      .then(checkpoint)
      .then(hook)
      .then(hook)
      .expect(turnCount == 1 and compactionCount == 1)
}
