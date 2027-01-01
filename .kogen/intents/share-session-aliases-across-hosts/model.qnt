module shared_aliases {
  type Record = { session: str, stamp: int }

  val hosts = Set("workstation", "farbox")
  val sessions = Set("first", "second", "cleared")

  var records: str -> Record
  var reachable: str -> bool
  var newest: int

  action init = all {
    records' = hosts.mapBy(_ => { session: "cleared", stamp: 0 }),
    reachable' = hosts.mapBy(_ => true),
    newest' = 0,
  }

  pure def later(a: Record, b: Record): Record = if (b.stamp > a.stamp) b else a

  action write(host: str, session: str): bool = {
    val peer = if (host == "workstation") "farbox" else "workstation"
    val known = if (reachable.get(peer)) later(records.get(host), records.get(peer)) else records.get(host)
    val record = { session: session, stamp: if (newest + 1 > known.stamp) newest + 1 else known.stamp + 1 }
    all {
      records' = hosts.mapBy(h => if (h == host or reachable.get(h)) later(records.get(h), record) else records.get(h)),
      newest' = record.stamp,
      reachable' = reachable,
    }
  }

  action resolve(host: str): bool = {
    val peer = if (host == "workstation") "farbox" else "workstation"
    all {
      reachable.get(peer),
      records' = records.set(host, later(records.get(host), records.get(peer))),
      newest' = newest,
      reachable' = reachable,
    }
  }

  action toggle(host: str): bool = all {
    reachable' = reachable.set(host, not(reachable.get(host))),
    records' = records,
    newest' = newest,
  }

  action step = {
    nondet host = hosts.oneOf()
    nondet session = sessions.oneOf()
    any {
      write(host, session),
      resolve(host),
      toggle(host),
    }
  }

  // invariant: latestChangeIsKnownSomewhere
  val latestChangeIsKnownSomewhere = hosts.exists(h => records.get(h).stamp == newest)

  // invariant: equalStampsAgree
  val equalStampsAgree = hosts.forall(a => hosts.forall(b =>
    records.get(a).stamp == records.get(b).stamp implies records.get(a) == records.get(b)))

  val safety = latestChangeIsKnownSomewhere and equalStampsAgree
}
