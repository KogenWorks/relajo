module first_run_setup {
  var relajoEntries: int
  var unrelatedEntries: int
  var backups: int
  var dryRuns: int

  action init = all {
    relajoEntries' = 0,
    unrelatedEntries' = 1,
    backups' = 0,
    dryRuns' = 0,
  }

  action dryRun = all {
    dryRuns' = dryRuns + 1,
    relajoEntries' = relajoEntries,
    unrelatedEntries' = unrelatedEntries,
    backups' = backups,
  }

  action setup = all {
    relajoEntries' = 1,
    unrelatedEntries' = unrelatedEntries,
    backups' = if (relajoEntries == 0) backups + 1 else backups,
    dryRuns' = dryRuns,
  }

  action step = any { dryRun, setup }

  // invariant: noDuplicateEntries
  val noDuplicateEntries = relajoEntries <= 1

  // invariant: unrelatedEntriesPreserved
  val unrelatedEntriesPreserved = unrelatedEntries == 1

  // invariant: backupOnlyOnChange
  val backupOnlyOnChange = backups == relajoEntries

  // invariant: safety
  val safety = and { noDuplicateEntries, unrelatedEntriesPreserved, backupOnlyOnChange }
}
