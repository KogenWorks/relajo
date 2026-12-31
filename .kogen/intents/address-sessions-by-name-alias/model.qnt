module aliasSync {
  type Entry = { session: str, stamp: int }

  val hosts = Set("local", "farbox")
  val sessions = Set("first", "second")
  val cleared = ""

  var entries: str -> Entry
  var latest: Entry
  var synced: bool

  pure def newer(mine: Entry, theirs: Entry): Entry =
    if (theirs.stamp > mine.stamp) theirs else mine

  action init = all {
    entries' = hosts.mapBy(_ => { session: cleared, stamp: 0 }),
    latest' = { session: cleared, stamp: 0 },
    synced' = true,
  }

  action write(host: str, session: str): bool = all {
    val entry = { session: session, stamp: latest.stamp + 1 }
    all {
      entries' = entries.set(host, entry),
      latest' = entry,
      synced' = false,
    }
  }

  action sync = all {
    val merged = newer(entries.get("local"), entries.get("farbox"))
    entries' = hosts.mapBy(_ => merged),
    latest' = latest,
    synced' = true,
  }

  action step = any {
    nondet host = hosts.oneOf()
    nondet session = sessions.union(Set(cleared)).oneOf()
    write(host, session),
    sync,
  }

  // invariant: syncedHostsResolveToTheLatestAssignment
  val syncedHostsResolveToTheLatestAssignment =
    synced implies hosts.forall(host => entries.get(host) == latest)

  // invariant: noHostIsAheadOfTheLatestAssignment
  val noHostIsAheadOfTheLatestAssignment =
    hosts.forall(host => entries.get(host).stamp <= latest.stamp)

  val safety = and {
    syncedHostsResolveToTheLatestAssignment,
    noHostIsAheadOfTheLatestAssignment,
  }
}
