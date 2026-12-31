module model {
  val sessions = Set("s1", "s2")
  val peers = Set("a", "b")

  var owner: str -> str
  var cache: str -> str
  var probes: str -> int

  action init = all {
    nondet placement = sessions.setOfMaps(peers.union(Set("nowhere"))).oneOf()
    owner' = placement,
    cache' = sessions.mapBy(_ => "unknown"),
    probes' = sessions.mapBy(_ => 0),
  }

  action lookup(s: str): bool = all {
    owner' = owner,
    if (cache.get(s) != "unknown") all {
      cache' = cache,
      probes' = probes,
    } else all {
      cache' = if (owner.get(s) == "nowhere") cache else cache.set(s, owner.get(s)),
      probes' = probes.set(s, probes.get(s) + 1),
    },
  }

  action step = {
    nondet s = sessions.oneOf()
    lookup(s)
  }

  // invariant: cacheNamesTheOwner
  val cacheNamesTheOwner = sessions.forall(s => cache.get(s) == "unknown" or cache.get(s) == owner.get(s))

  // invariant: knownSessionsAreProbedOnce
  val knownSessionsAreProbedOnce = sessions.forall(s => owner.get(s) != "nowhere" implies probes.get(s) <= 1)
}
