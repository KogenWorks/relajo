const { Given, When, Then, After, BeforeAll, AfterAll } = require('@cucumber/cucumber');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const { spawnSync } = require('node:child_process');
const { DatabaseSync } = require('node:sqlite');

const walHeaderBytes = 32;
const walFrameHeaderBytes = 24;

const expectedTables = [
  'capabilities', 'catalog_sync', 'commitments', 'conversation_roots', 'dispatch_refusals', 'events',
  'guard_overrides', 'handoffs', 'host_snapshots', 'hosts', 'jobs', 'messages', 'meters', 'promises',
  'session_aliases', 'session_hosts', 'sessions', 'sessions_fts', 'usage_errors', 'usage_readings',
];

const expectedIndexes = [
  'idx_commitments_session_status', 'idx_events_created_at', 'idx_events_kind_created',
  'idx_guard_overrides_command', 'idx_jobs_created_at', 'idx_jobs_session_id', 'idx_jobs_status_host_lease',
  'idx_messages_session_delivered', 'idx_sessions_activity', 'idx_sessions_created_at', 'idx_sessions_host',
  'idx_sessions_job_id', 'idx_sessions_last_seen', 'idx_sessions_parent_session_id', 'idx_sessions_state_host',
  'idx_sessions_stats',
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
`;

let buildDir;
let relBinary;

BeforeAll({ timeout: 600000 }, function () {
  buildDir = fs.mkdtempSync(path.join(os.tmpdir(), 'rel-once-bin-'));
  relBinary = path.join(buildDir, 'rel');
  const built = spawnSync('go', ['build', '-o', relBinary, './cmd/rel'], { encoding: 'utf8' });
  assert.equal(built.status, 0, built.stderr);
});

AfterAll(function () {
  fs.rmSync(buildDir, { recursive: true, force: true });
});

After(function () {
  if (!this.schemaCommits) return;
  this.schemaCommits.holder.close();
  fs.rmSync(this.schemaCommits.root, { recursive: true, force: true });
});

function holdDatabase(world, setup) {
  const root = fs.mkdtempSync(path.join(os.tmpdir(), 'rel-once-'));
  const home = path.join(root, 'home');
  fs.mkdirSync(home);
  const db = path.join(root, 'rel.db');
  const holder = new DatabaseSync(db);
  holder.exec('PRAGMA journal_mode=WAL; PRAGMA wal_autocheckpoint=0;');
  setup(holder);
  emptyLog(holder);
  world.schemaCommits = { root, home, db, holder };
}

function emptyLog(holder) {
  holder.prepare('PRAGMA wal_checkpoint(TRUNCATE)').all();
}

function openWithRel(state, db = state.db) {
  const result = spawnSync(relBinary, ['--db', db, 'sessions', 'list'], {
    cwd: state.root,
    env: { HOME: state.home, PATH: '/usr/bin:/bin' },
    encoding: 'utf8',
    timeout: 20000,
  });
  assert.equal(result.status, 0, `got rel sessions list ${result.error ?? ''}${result.stdout}${result.stderr}, want success`);
}

function countCommits(db) {
  const log = fs.readFileSync(`${db}-wal`);
  if (log.length === 0) return 0;
  const frameBytes = walFrameHeaderBytes + log.readUInt32BE(8);
  const salts = log.subarray(16, 24);
  let commits = 0;
  for (let at = walHeaderBytes; at + frameBytes <= log.length; at += frameBytes) {
    const sizeAfterCommit = log.readUInt32BE(at + 4);
    if (sizeAfterCommit !== 0 && log.subarray(at + 8, at + 16).equals(salts)) commits += 1;
  }
  return commits;
}

function names(db, type) {
  return db.prepare('SELECT name FROM sqlite_master WHERE type = ?').all(type).map((row) => row.name);
}

function columns(db, table) {
  return db.prepare('SELECT name FROM pragma_table_info(?)').all(table).map((row) => row.name).sort();
}

Given('repair-main-8e17dbb1: an empty database whose write-ahead log is kept', function () {
  holdDatabase(this, (db) => db.prepare('SELECT name FROM sqlite_master').all());
});

Given('repair-main-8e17dbb1: an older database holding capability {string} whose write-ahead log is kept', function (capability) {
  holdDatabase(this, (db) => {
    db.exec(olderSchema);
    db.prepare('INSERT INTO capabilities (name, max_concurrent, created_at) VALUES (?, 3, 1234)').run(capability);
  });
});

Given('repair-main-8e17dbb1: a table and an index are removed and the log is emptied', function () {
  this.schemaCommits.holder.exec('DROP TABLE promises; DROP INDEX idx_sessions_host;');
  emptyLog(this.schemaCommits.holder);
});

Given('repair-main-8e17dbb1: rel opens the database', function () {
  openWithRel(this.schemaCommits);
});

Then('repair-main-8e17dbb1: the log holds {int} commit(s)', function (want) {
  const got = countCommits(this.schemaCommits.db);
  assert.equal(got, want, `got ${got} commits, want ${want}`);
});

Then('repair-main-8e17dbb1: the database is at schema version {int} with its tables and indexes', function (version) {
  const db = this.schemaCommits.holder;
  assert.equal(db.prepare('PRAGMA user_version').get().user_version, version);
  const tables = names(db, 'table');
  const indexes = names(db, 'index');
  assert.deepEqual(expectedTables.filter((name) => !tables.includes(name)), [], 'got missing tables, want none');
  assert.deepEqual(expectedIndexes.filter((name) => !indexes.includes(name)), [], 'got missing indexes, want none');
});

Then('repair-main-8e17dbb1: the database has the same columns as a newly created one', function () {
  const freshPath = path.join(this.schemaCommits.root, 'fresh.db');
  openWithRel(this.schemaCommits, freshPath);
  const fresh = new DatabaseSync(freshPath);
  try {
    for (const table of expectedTables) {
      assert.deepEqual(columns(this.schemaCommits.holder, table), columns(fresh, table), `got different columns in ${table}`);
    }
  } finally {
    fresh.close();
  }
});

Then('repair-main-8e17dbb1: capability {string} is still stored', function (capability) {
  const row = this.schemaCommits.holder.prepare('SELECT max_concurrent FROM capabilities WHERE name = ?').get(capability);
  assert.equal(row?.max_concurrent, 3, `got ${JSON.stringify(row)}, want max_concurrent 3`);
});

Then('repair-main-8e17dbb1: the removed table and index are still missing', function () {
  const db = this.schemaCommits.holder;
  assert.ok(!names(db, 'table').includes('promises'), 'got table promises recreated, want it left missing');
  assert.ok(!names(db, 'index').includes('idx_sessions_host'), 'got index idx_sessions_host recreated, want it left missing');
});
