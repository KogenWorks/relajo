module runner {
  pure val JOBS = Set("j1", "j2", "j3")
  pure val IDEMPOTENT_JOBS = Set("j1")
  pure val MAX_CONCURRENT = 2
  pure val HANDOFFS = Set("h1", "h2")
  pure val TERMINAL = Set("finished", "failed")

  var status: str -> str
  var leaseExpired: str -> bool
  var endings: str -> int
  var wakes: str -> int
  var handoff: str -> str
  var completions: str -> int

  val running = JOBS.filter(j => status.get(j).in(Set("running", "unreachable")))

  def isRunning(j) = status.get(j) == "running"
  def claimable(j) = and { status.get(j) == "queued", running.size() < MAX_CONCURRENT }
  def wakeable(j) = and { status.get(j).in(TERMINAL), wakes.get(j) == 0 }
  def completable(h) = handoff.get(h) == "open"

  action init = all {
    status' = JOBS.mapBy(_ => "queued"),
    leaseExpired' = JOBS.mapBy(_ => false),
    endings' = JOBS.mapBy(_ => 0),
    wakes' = JOBS.mapBy(_ => 0),
    handoff' = HANDOFFS.mapBy(_ => "absent"),
    completions' = HANDOFFS.mapBy(_ => 0),
  }

  action claim(j: str): bool = all {
    claimable(j),
    status' = status.set(j, "running"),
    leaseExpired' = leaseExpired.set(j, false),
    endings' = endings,
    wakes' = wakes,
    handoff' = handoff,
    completions' = completions,
  }

  action end(j: str, outcome: str): bool = all {
    status' = status.set(j, outcome),
    leaseExpired' = leaseExpired.set(j, false),
    endings' = endings.setBy(j, n => n + 1),
    wakes' = wakes,
    handoff' = handoff,
    completions' = completions,
  }

  action finish(j: str, exitCode: int): bool = all {
    isRunning(j),
    end(j, if (exitCode == 0) "finished" else "failed"),
  }

  action stop(j: str): bool = all {
    status.get(j).in(Set("queued", "running", "unreachable")),
    end(j, "failed"),
  }

  action loseHost(j: str): bool = all {
    isRunning(j),
    status' = status.set(j, "unreachable"),
    leaseExpired' = leaseExpired.set(j, false),
    endings' = endings,
    wakes' = wakes,
    handoff' = handoff,
    completions' = completions,
  }

  action recoverHost(j: str, reported: str): bool = all {
    status.get(j) == "unreachable",
    if (reported.in(TERMINAL)) end(j, reported) else all {
      status' = status.set(j, reported),
      leaseExpired' = leaseExpired,
      endings' = endings,
      wakes' = wakes,
      handoff' = handoff,
      completions' = completions,
    },
  }

  action expireLease(j: str): bool = all {
    isRunning(j),
    not(leaseExpired.get(j)),
    leaseExpired' = leaseExpired.set(j, true),
    status' = status,
    endings' = endings,
    wakes' = wakes,
    handoff' = handoff,
    completions' = completions,
  }

  action requeue(j: str): bool = all {
    status' = status.set(j, "queued"),
    leaseExpired' = leaseExpired.set(j, false),
    endings' = endings,
    wakes' = wakes,
    handoff' = handoff,
    completions' = completions,
  }

  action reap(j: str): bool = all {
    isRunning(j),
    leaseExpired.get(j),
    if (j.in(IDEMPOTENT_JOBS)) requeue(j) else end(j, "failed"),
  }

  action wakeParent(j: str): bool = all {
    wakeable(j),
    wakes' = wakes.setBy(j, n => n + 1),
    status' = status,
    leaseExpired' = leaseExpired,
    endings' = endings,
    handoff' = handoff,
    completions' = completions,
  }

  action openHandoff(h: str): bool = all {
    handoff.get(h) == "absent",
    handoff' = handoff.set(h, "open"),
    status' = status,
    leaseExpired' = leaseExpired,
    endings' = endings,
    wakes' = wakes,
    completions' = completions,
  }

  action completeHandoff(h: str): bool = all {
    completable(h),
    handoff' = handoff.set(h, "done"),
    completions' = completions.setBy(h, n => n + 1),
    status' = status,
    leaseExpired' = leaseExpired,
    endings' = endings,
    wakes' = wakes,
  }

  action step = {
    nondet j = JOBS.oneOf()
    nondet h = HANDOFFS.oneOf()
    nondet exitCode = Set(0, 1).oneOf()
    nondet reported = Set("running", "finished", "failed").oneOf()
    any {
      loseHost(j),
      recoverHost(j, reported),
      claim(j),
      finish(j, exitCode),
      stop(j),
      expireLease(j),
      reap(j),
      wakeParent(j),
      openHandoff(h),
      completeHandoff(h),
    }
  }

  val capabilityLimit = running.size() <= MAX_CONCURRENT
  val jobEndsOnce = JOBS.forall(j =>
    endings.get(j) == (if (status.get(j).in(TERMINAL)) 1 else 0))
  val oneWakePerJob = JOBS.forall(j =>
    and {
      wakes.get(j) <= 1,
      wakes.get(j) == 1 implies status.get(j).in(TERMINAL),
    })
  val oneCompletionPerHandoff = HANDOFFS.forall(h =>
    completions.get(h) == (if (handoff.get(h) == "done") 1 else 0))
  val safety = and {
    capabilityLimit,
    jobEndsOnce,
    oneWakePerJob,
    oneCompletionPerHandoff,
  }

  run capabilityLimitHoldsBackTheThirdJobTest =
    init
      .then(claim("j1"))
      .then(claim("j2"))
      .expect(not(claimable("j3")))
      .then(finish("j1", 0))
      .then(claim("j3"))
      .expect(safety)

  run stoppedJobIsNotFinishedAgainTest =
    init
      .then(claim("j1"))
      .then(stop("j1"))
      .expect(and { not(isRunning("j1")), status.get("j1") == "failed", safety })

  run expiredIdempotentJobIsRequeuedTest =
    init
      .then(claim("j1"))
      .then(expireLease("j1"))
      .then(reap("j1"))
      .expect(and { status.get("j1") == "queued", endings.get("j1") == 0, safety })

  run expiredOtherJobFailsTest =
    init
      .then(claim("j2"))
      .then(expireLease("j2"))
      .then(reap("j2"))
      .expect(and { status.get("j2") == "failed", safety })

  run unreachableJobIsNotEndedUntilTheHostAnswersTest =
    init
      .then(claim("j1"))
      .then(loseHost("j1"))
      .expect(and { not(wakeable("j1")), endings.get("j1") == 0, safety })
      .then(recoverHost("j1", "finished"))
      .expect(and { status.get("j1") == "finished", safety })

  run parentIsWokenOnceTest =
    init
      .then(claim("j1"))
      .then(finish("j1", 1))
      .then(wakeParent("j1"))
      .expect(and { not(wakeable("j1")), safety })

  run handoffCompletesOnceTest =
    init
      .then(openHandoff("h1"))
      .then(completeHandoff("h1"))
      .expect(and { not(completable("h1")), safety })
}
