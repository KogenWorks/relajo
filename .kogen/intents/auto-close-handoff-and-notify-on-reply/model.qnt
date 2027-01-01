module handoff_reply {
  pure val HANDOFFS = Set("notifiesRequester", "notifiesThird")

  var status: str -> str
  var completions: str -> int
  var requesterWoken: bool
  var thirdNotified: bool
  var replied: bool

  action init = all {
    status' = HANDOFFS.mapBy(_ => "open"),
    completions' = HANDOFFS.mapBy(_ => 0),
    requesterWoken' = false,
    thirdNotified' = false,
    replied' = false,
  }

  action send(fromReceiver: bool, toRequester: bool, needsOwner: bool): bool = {
    val reply = and { fromReceiver, toRequester, not(needsOwner) }
    val closing = HANDOFFS.filter(h => reply and status.get(h) == "open")
    all {
      status' = HANDOFFS.mapBy(h => if (h.in(closing)) "done" else status.get(h)),
      completions' = HANDOFFS.mapBy(h => completions.get(h) + (if (h.in(closing)) 1 else 0)),
      requesterWoken' = (requesterWoken or closing.size() > 0),
      thirdNotified' = (thirdNotified or "notifiesThird".in(closing)),
      replied' = (replied or reply),
    }
  }

  action markDone(h: str): bool = all {
    status.get(h) == "open",
    status' = status.set(h, "done"),
    completions' = completions.setBy(h, n => n + 1),
    requesterWoken' = (requesterWoken or h == "notifiesRequester"),
    thirdNotified' = (thirdNotified or h == "notifiesThird"),
    replied' = replied,
  }

  action step = {
    nondet fromReceiver = Set(true, false).oneOf()
    nondet toRequester = Set(true, false).oneOf()
    nondet needsOwner = Set(true, false).oneOf()
    nondet h = HANDOFFS.oneOf()
    any {
      send(fromReceiver, toRequester, needsOwner),
      markDone(h),
    }
  }

  val completesOnce = HANDOFFS.forall(h =>
    completions.get(h) == (if (status.get(h) == "done") 1 else 0))
  val replyLeavesNothingOpen = replied implies HANDOFFS.forall(h => status.get(h) == "done")
  val requesterHears = status.get("notifiesRequester") == "done" implies requesterWoken
  val thirdHears = status.get("notifiesThird") == "done" implies thirdNotified
  val safety = and { completesOnce, replyLeavesNothingOpen, requesterHears, thirdHears }

  run replyClosesBothTest =
    init
      .then(send(true, true, false))
      .expect(and { status.get("notifiesRequester") == "done", status.get("notifiesThird") == "done", safety })

  run ownerRequestKeepsOpenTest =
    init
      .then(send(true, true, true))
      .expect(and { status.get("notifiesRequester") == "open", safety })
}
