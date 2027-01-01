module schemaVersion {
  val currentVersion = 1
  val statements = Set("tables", "columns", "indexes")

  var recorded: int
  var applied: Set[str]
  var migrating: bool

  action init = all {
    recorded' = 0,
    applied' = Set(),
    migrating' = false,
  }

  action open = all {
    not(migrating),
    migrating' = recorded < currentVersion,
    recorded' = recorded,
    applied' = applied,
  }

  action apply(statement: str): bool = all {
    migrating,
    applied' = applied.union(Set(statement)),
    recorded' = recorded,
    migrating' = migrating,
  }

  action record = all {
    migrating,
    applied == statements,
    recorded' = currentVersion,
    applied' = applied,
    migrating' = false,
  }

  action interrupt = all {
    migrating' = false,
    recorded' = recorded,
    applied' = applied,
  }

  action step = any {
    open,
    nondet statement = statements.oneOf()
    apply(statement),
    record,
    interrupt,
  }

  // invariant: currentVersionImpliesCompleteSchema
  val currentVersionImpliesCompleteSchema =
    recorded == currentVersion implies applied == statements

  // invariant: currentDatabaseIsNeverMigrating
  val currentDatabaseIsNeverMigrating =
    recorded == currentVersion implies not(migrating)

  val safety = and {
    currentVersionImpliesCompleteSchema,
    currentDatabaseIsNeverMigrating,
  }
}
