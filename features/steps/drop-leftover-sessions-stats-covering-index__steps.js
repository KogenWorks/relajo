const { Given, When, Then, After } = require('@cucumber/cucumber');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const { spawnSync } = require('node:child_process');
const { DatabaseSync } = require('node:sqlite');

function openWithRel(store) {
  const result = spawnSync(store.binary, ['--db', store.db, 'sessions', 'list'], {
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

After(function () {
  if (this.leftoverIndexStore) fs.rmSync(this.leftoverIndexStore.root, { recursive: true, force: true });
});

Given('drop-leftover-sessions-stats-covering-index: a database at schema version {int} holding the leftover index {string}', { timeout: 115000 }, function (version, index) {
  const root = fs.mkdtempSync(path.join(os.tmpdir(), 'rel-leftover-index-'));
  const store = { root, home: path.join(root, 'home'), db: path.join(root, 'rel.db'), binary: path.join(root, 'rel') };
  this.leftoverIndexStore = store;
  fs.mkdirSync(store.home);
  const built = spawnSync('go', ['build', '-o', store.binary, './cmd/rel'], { encoding: 'utf8', timeout: 90000 });
  assert.equal(built.status, 0, `${built.error ?? ''}${built.stderr}`);
  openWithRel(store);
  query(store.db, (db) => db.exec(`
    CREATE INDEX "${index}" ON sessions(job_id, namespace, harness, created_at);
    PRAGMA user_version = ${version};
  `));
});

When('drop-leftover-sessions-stats-covering-index: rel opens the database', { timeout: 30000 }, function () {
  openWithRel(this.leftoverIndexStore);
});

Then('drop-leftover-sessions-stats-covering-index: the only stats index on sessions is {string}', function (want) {
  const got = query(this.leftoverIndexStore.db, (db) => db
    .prepare("SELECT name FROM sqlite_master WHERE type = 'index' AND tbl_name = 'sessions' ORDER BY name")
    .all()
    .map((row) => row.name)
    .filter((name) => name.startsWith('idx_sessions_stats')));
  assert.deepEqual(got, [want], `got stats indexes ${JSON.stringify(got)}, want only ${want}`);
});
