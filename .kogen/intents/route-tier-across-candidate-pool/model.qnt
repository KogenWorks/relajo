module candidate_pool {
  val Candidates: Set[int] = 1.to(3)
  val Listed: Set[int] = 1.to(2)
  val NoReset = 0

  var reset: int -> int
  var eligible: int -> bool
  var chosen: int

  pure def sooner(a: int, b: int, resets: int -> int): bool =
    or {
      resets.get(a) != NoReset and resets.get(b) == NoReset,
      resets.get(a) != NoReset and resets.get(b) != NoReset and resets.get(a) < resets.get(b),
      resets.get(a) == resets.get(b) and a < b,
    }

  pure def pick(open: Set[int], resets: int -> int): int =
    open.fold(0, (best, c) => if (best == 0 or sooner(c, best, resets)) c else best)

  action init = all {
    reset' = Candidates.mapBy(_ => NoReset),
    eligible' = Candidates.mapBy(_ => false),
    chosen' = 0,
  }

  action step = {
    nondet resets = Candidates.setOfMaps(0.to(3)).oneOf()
    nondet open = Candidates.setOfMaps(Set(true, false)).oneOf()
    all {
      reset' = resets,
      eligible' = open,
      chosen' = pick(Listed.filter(c => open.get(c)), resets),
    }
  }

  // invariant: listed_only
  val listed_only = chosen == 0 or Listed.contains(chosen)

  // invariant: eligible_only
  val eligible_only = chosen == 0 or eligible.get(chosen)

  // invariant: waits_only_when_nothing_eligible
  val waits_only_when_nothing_eligible =
    chosen == 0 implies Listed.forall(c => not(eligible.get(c)))

  // invariant: earliest_reset_then_order
  val earliest_reset_then_order =
    chosen != 0 implies Listed.filter(c => eligible.get(c) and c != chosen).forall(c => sooner(chosen, c, reset))

  val safety = and {
    listed_only,
    eligible_only,
    waits_only_when_nothing_eligible,
    earliest_reset_then_order,
  }
}
