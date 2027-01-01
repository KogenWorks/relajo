const { Given, When, Then, After, BeforeAll, AfterAll } = require('@cucumber/cucumber');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const { spawnSync } = require('node:child_process');
const { DatabaseSync } = require('node:sqlite');

const tables = [
  'capabilities', 'catalog_sync', 'commitments', 'dispatch_refusals', 'events', 'guard_overrides', 'handoffs',
  'host_snapshots', 'hosts', 'jobs', 'messages', 'meters', 'promises', 'session_aliases', 'session_hosts',
  'sessions', 'sessions_fts', 'usage_errors', 'usage_readings',
];

const indexes = [
  'idx_commitments_session_status', 'idx_events_created_at', 'idx_events_kind_created',
  'idx_guard_overrides_command', 'idx_jobs_status_host_lease', 'idx_messages_session_delivered',
  'idx_sessions_created_at', 'idx_sessions_host', 'idx_sessions_job_id', 'idx_sessions_last_seen',
  'idx_sessions_parent_session_id', 'idx_sessions_state_host',
];

const olderSchema = `
  CREATE TABLE capabilities (name TEXT PRIMARY KEY, max_concurrent INTEGER NOT NULL, created_at INTEGER NOT NULL);
  CREATE TABLE sessions (
    id TEXT PRIMARY KEY, namespace TEXT NOT NULL DEFAULT 'default', harness TEXT NOT NULL,
    transcript TEXT NOT NULL DEFAULT '', job_id TEXT NOT NULL DEFAULT '', parent_session_id TEXT NOT NULL DEFAULT '',
    family TEXT NOT NULL DEFAULT '', model TEXT NOT NULL DEFAULT '', depth INTEGER NOT NULL DEFAULT 0,
    host TEXT NOT NULL DEFAULT '', started_at INTEGER NOT NULL DEFAULT 0, last_checked_at INTEGER NOT NULL DEFAULT 0,
    last_action TEXT NOT NULL DEFAULT '', last_entry_at INTEGER NOT NULL DEFAULT 0,
    last_entry_count INTEGER NOT NULL DEFAULT 0, state TEXT NOT NULL DEFAULT '',
    stuck_cleared_at INTEGER NOT NULL DEFAULT 0, stuck_cleared_count INTEGER NOT NULL DEFAULT 0,
    stuck_cleared_entry_at INTEGER NOT NULL DEFAULT 0, last_ping_at INTEGER NOT NULL DEFAULT 0,
    last_ping_entry_count INTEGER NOT NULL DEFAULT 0, last_ping_entry_at INTEGER NOT NULL DEFAULT 0,
    created_at INTEGER NOT NULL, updated_at INTEGER NOT NULL
  );
  CREATE TABLE jobs (
    id TEXT PRIMARY KEY, namespace TEXT NOT NULL DEFAULT 'default', capability TEXT NOT NULL,
    command_json TEXT NOT NULL, cwd TEXT NOT NULL, status TEXT NOT NULL, exit_code INTEGER,
    result TEXT NOT NULL DEFAULT '', idempotent INTEGER NOT NULL DEFAULT 0,
    parent_session_id TEXT NOT NULL DEFAULT '', session_id TEXT NOT NULL DEFAULT '', tier TEXT NOT NULL DEFAULT '',
    depth INTEGER NOT NULL DEFAULT 0, warn_depth_exceeded INTEGER NOT NULL DEFAULT 0, pid INTEGER, pgid INTEGER,
    proc_start_time TEXT NOT NULL DEFAULT '', lease_expires_at INTEGER, wake_sent INTEGER NOT NULL DEFAULT 0,
    created_at INTEGER NOT NULL, started_at INTEGER, finished_at INTEGER, updated_at INTEGER NOT NULL
  );
  CREATE TABLE messages (
    id TEXT PRIMARY KEY, namespace TEXT NOT NULL DEFAULT 'default', session_id TEXT NOT NULL DEFAULT '',
    job_id TEXT NOT NULL DEFAULT '', kind TEXT NOT NULL, body TEXT NOT NULL, created_at INTEGER NOT NULL
  );
  CREATE TABLE host_snapshots (
    host TEXT PRIMARY KEY, os TEXT NOT NULL, arch TEXT NOT NULL, cpu_cores INTEGER NOT NULL,
    total_memory_bytes INTEGER NOT NULL, free_disk_bytes INTEGER NOT NULL,
    agent_clis_json TEXT NOT NULL DEFAULT '[]', runtimes_json TEXT NOT NULL DEFAULT '[]', probed_at INTEGER NOT NULL
  );
`;

let buildDir;
let relBinary;

BeforeAll({ timeout: 600000 }, function () {
  buildDir = fs.mkdtempSync(path.join(os.tmpdir(), 'rel-schema-bin-'));
  relBinary = path.join(buildDir, 'rel');
  const built = spawnSync('go', ['build', '-o', relBinary, './cmd/rel'], { encoding: 'utf8' });
  assert.equal(built.status, 0, built.stderr);
});

AfterAll(function () {
  fs.rmSync(buildDir, { recursive: true, force: true });
});

After(function () {
  if (this.schemaStore) fs.rmSync(this.schemaStore.root, { recursive: true, force: true });
});

function newStore(world) {
  const root = fs.mkdtempSync(path.join(os.tmpdir(), 'rel-schema-'));
  world.schemaStore = { root, home: path.join(root, 'home'), db: path.join(root, 'rel.db') };
  fs.mkdirSync(world.schemaStore.home);
  return world.schemaStore;
}

function openWithRel(store, db = store.db) {
  const result = spawnSync(relBinary, ['--db', db, 'sessions', 'list'], {
    cwd: store.root,
    env: { HOME: store.home, PATH: '/usr/bin:/bin' },
    encoding: 'utf8',
    timeout: 20000,
  });
  assert.equal(result.status, 0, `got rel sessions list ${result.error ?? ''}${result.stdout}${result.stderr}, want success`);
}

function query(file, work) {
  const handle = new DatabaseSync(file);
  try {
    return work(handle);
  } finally {
    handle.close();
  }
}

function names(file, type) {
  return query(file, (db) => db.prepare('SELECT name FROM sqlite_master WHERE type = ?').all(type).map((row) => row.name));
}

function columns(file, table) {
  return query(file, (db) => db.prepare('SELECT name FROM pragma_table_info(?)').all(table).map((row) => row.name).sort());
}

function removeTableAndIndex(store) {
  query(store.db, (db) => db.exec('DROP TABLE promises; DROP INDEX idx_sessions_host;'));
}

function assertStillRemoved(store) {
  assert.ok(!names(store.db, 'table').includes('promises'), 'got table promises recreated, want schema statements skipped');
  assert.ok(!names(store.db, 'index').includes('idx_sessions_host'), 'got index idx_sessions_host recreated, want schema statements skipped');
}

Given('a rel database initialized by a first rel command', function () {
  openWithRel(newStore(this));
});

Given("a table and an index are then removed from that database behind rel's back", function () {
  removeTableAndIndex(this.schemaStore);
});

Given('a path where no rel database exists yet', function () {
  assert.ok(!fs.existsSync(newStore(this).db));
});

Given('a rel database written by an older release with stored capability {string}', function (capability) {
  const store = newStore(this);
  query(store.db, (db) => {
    db.exec(olderSchema);
    db.prepare('INSERT INTO capabilities (name, max_concurrent, created_at) VALUES (?, 3, 1234)').run(capability);
  });
});

When('rel opens that database', function () {
  openWithRel(this.schemaStore);
});

When('rel opens that database again', function () {
  openWithRel(this.schemaStore);
});

Then('the removed table and index have not been recreated', function () {
  assertStillRemoved(this.schemaStore);
});

Then('the database has every rel table and index', function () {
  const presentTables = names(this.schemaStore.db, 'table');
  const presentIndexes = names(this.schemaStore.db, 'index');
  assert.deepEqual(tables.filter((name) => !presentTables.includes(name)), [], 'got missing tables, want none');
  assert.deepEqual(indexes.filter((name) => !presentIndexes.includes(name)), [], 'got missing indexes, want none');
});

Then('every table has the same columns as in a freshly created database', function () {
  const fresh = path.join(this.schemaStore.root, 'fresh.db');
  openWithRel(this.schemaStore, fresh);
  for (const table of tables) {
    assert.deepEqual(columns(this.schemaStore.db, table), columns(fresh, table), `got different columns in ${table}`);
  }
});

Then('the stored capability {string} is still there', function (capability) {
  const row = query(this.schemaStore.db, (db) => db.prepare('SELECT max_concurrent FROM capabilities WHERE name = ?').get(capability));
  assert.equal(row?.max_concurrent, 3, `got ${JSON.stringify(row)}, want max_concurrent 3`);
});

Then('a table and an index removed afterwards are not recreated by the next rel command', function () {
  removeTableAndIndex(this.schemaStore);
  openWithRel(this.schemaStore);
  assertStillRemoved(this.schemaStore);
});
