module meterBackoff {
  pure val interval = 5
  pure val maxDelay = 60

  var delay: int

  action init = delay' = 0

  action unreachable = delay' = if (delay == 0) interval
    else if (2 * delay > maxDelay) maxDelay
    else 2 * delay

  action answered = delay' = 0

  action step = any { unreachable, answered }

  // invariant: delayStaysBetweenZeroAndOneHour
  val delayStaysBetweenZeroAndOneHour = delay == 0 or (delay >= interval and delay <= maxDelay)
}
