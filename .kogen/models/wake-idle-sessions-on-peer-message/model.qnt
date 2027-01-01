module model {
  // One wake-enabled peer message, woken by the sending process and by rel serve.
  var status: str
  var idle: bool
  var claimedBy: Set[str]
  var attemptedAfterDelivery: bool

  action init = all {
    status' = "pending",
    idle' = false,
    claimedBy' = Set(),
    attemptedAfterDelivery' = false,
  }

  action claim(waker: str): bool = all {
    status == "pending",
    claimedBy == Set(),
    idle,
    claimedBy' = Set(waker),
    attemptedAfterDelivery' = or(attemptedAfterDelivery, status == "delivered"),
    status' = status,
    idle' = idle,
  }

  action finish(result: str): bool = all {
    claimedBy != Set(),
    claimedBy' = Set(),
    status' = if (status == "delivered") "delivered" else result,
    idle' = idle,
    attemptedAfterDelivery' = attemptedAfterDelivery,
  }

  action hookDelivers = all {
    status != "delivered",
    status' = "delivered",
    idle' = idle,
    claimedBy' = claimedBy,
    attemptedAfterDelivery' = attemptedAfterDelivery,
  }

  action targetChanges = all {
    idle' = not(idle),
    status' = status,
    claimedBy' = claimedBy,
    attemptedAfterDelivery' = attemptedAfterDelivery,
  }

  action step = any {
    claim("sender"),
    claim("serve"),
    finish("delivered"),
    finish("pending"),
    hookDelivers,
    targetChanges,
  }

  val oneAttemptInFlight = claimedBy.size() <= 1
  val noAttemptAfterDelivery = not(attemptedAfterDelivery)
  // invariant: safety
  val safety = oneAttemptInFlight and noAttemptAfterDelivery

  run failedWakeIsRetriedTest =
    init
      .then(targetChanges)
      .then(claim("serve"))
      .then(finish("pending"))
      .then(claim("serve"))
      .then(finish("delivered"))
      .then(claim("serve").fail())
}
