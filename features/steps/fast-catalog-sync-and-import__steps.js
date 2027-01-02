const { Given, When, Then, After } = require('@cucumber/cucumber');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const { spawnSync } = require('node:child_process');

const prefix = 'fast-catalog-sync-and-import: ';
const longText = 'worked on the catalog task. '.repeat(15);
const directory = '/work/project';
const stepLimit = { timeout: 115000 };

After(function () {
  if (this.catalogRoot) fs.rmSync(this.catalogRoot, { recursive: true, force: true });
});

function fixture(world) {
  const root = fs.mkdtempSync(path.join(os.tmpdir(), 'rel-catalog-'));
  world.catalogRoot = root;
  const made = { root, home: path.join(root, 'home'), bin: path.join(root, 'bin'), rel: path.join(root, 'rel') };
  fs.mkdirSync(made.home);
  fs.mkdirSync(made.bin);
  made.env = { HOME: made.home, PATH: `${made.bin}:/usr/bin:/bin:/usr/sbin:/sbin` };
  const built = spawnSync('go', ['build', '-o', made.rel, './cmd/rel'], { encoding: 'utf8', timeout: 100000 });
  assert.equal(built.status, 0, `got go build ./cmd/rel ${built.error ?? ''}${built.stderr}, want success`);
  return made;
}

function timed(made, db, args, input) {
  const started = process.hrtime.bigint();
  const result = spawnSync(made.rel, ['--db', db, ...args], {
    cwd: made.root, env: made.env, input, encoding: 'utf8', timeout: 20000, maxBuffer: 64 * 1024 * 1024,
  });
  const ms = Number(process.hrtime.bigint() - started) / 1e6;
  return { ms, db, status: result.status, out: result.stdout ?? '', failure: `${result.error ?? ''}${result.stderr ?? ''}` };
}

function rel(made, db, args, input) {
  const result = timed(made, db, args, input);
  assert.equal(result.status, 0, `got rel ${args.join(' ')} ${result.failure}, want success`);
  return result.out;
}

function best(attempts, budget, attempt) {
  let found;
  for (let index = 0; index < attempts; index++) {
    const result = attempt(index);
    if (!found || (result.status === 0 && result.ms < found.ms)) found = result;
    if (result.status !== 0 || result.ms <= budget) break;
  }
  return found;
}

function within(result, budget, what) {
  assert.equal(result.status, 0, `got ${what} failing after ${result.ms.toFixed(0)} ms ${result.failure}, want success`);
  assert.ok(result.ms <= budget, `got ${what} in ${result.ms.toFixed(0)} ms, want at most ${budget} ms`);
}

function withDatabase(db, use) {
  const { DatabaseSync } = require('node:sqlite');
  const opened = new DatabaseSync(db);
  try {
    opened.exec('PRAGMA busy_timeout = 10000');
    return use(opened);
  } finally {
    opened.close();
  }
}

function insertSessions(opened, ids, updatedAt, summary) {
  const insert = opened.prepare(`INSERT OR REPLACE INTO sessions
    (id, harness, host, cwd, first_prompt, summary, user_turn_count, created_at, updated_at)
    VALUES (?, 'claude', 'host-b', ?, ?, ?, 3, ?, ?)`);
  ids.forEach((id, index) => {
    const at = updatedAt(index);
    insert.run(id, directory, longText.slice(0, 120), summary, at, at);
  });
}

function indexSessions(opened) {
  opened.exec(`INSERT INTO sessions_fts (id, harness, host, cwd, kind, outcome, first_prompt, summary, pointers, family, model)
    SELECT id, harness, host, cwd, kind, outcome, first_prompt, summary, '', family, model FROM sessions
    WHERE id NOT IN (SELECT id FROM sessions_fts)`);
}

function seed(db, write) {
  withDatabase(db, (opened) => {
    opened.exec('BEGIN');
    write(opened);
    opened.exec('COMMIT');
  });
}

function copyDatabase(from, to) {
  for (const suffix of ['', '-wal']) {
    if (fs.existsSync(from + suffix)) fs.copyFileSync(from + suffix, to + suffix);
  }
}

const numbered = (name, count) => Array.from({ length: count }, (_, index) => `${name}-${index}`);
const oldTime = () => Math.floor(Date.now() / 1000) - 200000;

Given(prefix + 'a catalog of {int} sessions, one of them holding a secret', stepLimit, function (count) {
  const made = fixture(this);
  const secret = 'sk-' + 'abcdefghij'.repeat(2);
  const now = Math.floor(Date.now() / 1000) - 3600;
  const rows = numbered('full', count).map((id, index) => ({
    id, harness: 'claude', host: 'host-a', cwd: directory, model: 'claude-sonnet',
    first_prompt: longText.slice(0, 120),
    summary: index === 7 ? `needleword used ${secret} here. ${longText}` : longText,
    pointers: ['commit:abc1234'], user_turn_count: 3, started_at: now, last_activity_at: now,
  }));
  this.full = { made, secret, count, payload: JSON.stringify(rows) };
});

When(prefix + 'I time a full import of the catalog into an empty store', stepLimit, function () {
  const { made, payload } = this.full;
  this.full.result = best(3, 2000, (index) => timed(made, path.join(made.root, `full-${index}.db`), ['sessions', 'import'], payload));
});

When(prefix + 'I time a second import of the same catalog', stepLimit, function () {
  const { made, payload } = this.full;
  const db = this.full.result.db;
  this.full.result = best(3, 2000, () => {
    withDatabase(db, (opened) => opened.exec('UPDATE sessions SET updated_at = 1000'));
    return timed(made, db, ['sessions', 'import'], payload);
  });
});

Then(prefix + 'the import reports {int} sessions within {int} ms', function (count, budget) {
  const { result } = this.full;
  within(result, budget, 'the import');
  assert.match(result.out, new RegExp(`imported=${count}\\b`), `got ${result.out}, want imported=${count}`);
  const stored = withDatabase(result.db, (opened) => opened.prepare('SELECT COUNT(*) AS n FROM sessions').get().n);
  assert.equal(stored, count, `got ${stored} stored sessions, want ${count}`);
});

Then(prefix + 'the secret is redacted and a search finds its session', function () {
  const { made, secret, result } = this.full;
  const summary = withDatabase(result.db, (opened) => opened.prepare("SELECT summary FROM sessions WHERE id = 'full-7'").get().summary);
  assert.ok(summary.includes('[REDACTED]') && !summary.includes(secret), `got summary ${summary.slice(0, 80)}, want the secret redacted`);
  const found = rel(made, result.db, ['sessions', 'find', 'needleword']);
  assert.match(found, /\bfull-7\b/, `got ${found}, want full-7`);
});

Then(prefix + 'every session keeps its update time', function () {
  const moved = withDatabase(this.full.result.db, (opened) => opened.prepare('SELECT COUNT(*) AS n FROM sessions WHERE updated_at != 1000').get().n);
  assert.equal(moved, 0, `got ${moved} sessions with a new update time, want 0`);
});

Given(prefix + 'one store of {int} sessions and another of {int} sessions', stepLimit, function (small, large) {
  const made = fixture(this);
  const old = oldTime();
  this.deltaMade = made;
  this.deltaSince = old + 100000;
  this.stores = [small, large].map((count) => {
    const db = path.join(made.root, `store-${count}.db`);
    rel(made, db, ['sessions', 'list']);
    seed(db, (opened) => {
      insertSessions(opened, numbered('old', count), () => old, longText);
      indexSessions(opened);
    });
    return { count, db };
  });
});

When(prefix + 'I time the import of {int} new and {int} changed sessions into each store', stepLimit, function (added, changed) {
  const made = this.deltaMade;
  const row = (id) => ({ id, harness: 'claude', summary: `deltaword ${id}` });
  const payload = JSON.stringify([...numbered('new', added), ...numbered('old', changed)].map(row));
  for (const store of this.stores) {
    store.imported = best(5, 150, (index) => {
      const db = `${store.db}.${index}`;
      copyDatabase(store.db, db);
      return timed(made, db, ['sessions', 'import'], payload);
    });
  }
});

Then(prefix + 'each delta import reports {int} sessions within {int} ms', function (count, budget) {
  for (const store of this.stores) {
    within(store.imported, budget, `the delta import into ${store.count} sessions`);
    assert.match(store.imported.out, new RegExp(`imported=${count}\\b`), `got ${store.imported.out}, want imported=${count}`);
  }
});

Then(prefix + 'each store finds the changed sessions by their new summary and keeps their directory', function () {
  for (const store of this.stores) {
    const found = rel(this.deltaMade, store.imported.db, ['sessions', 'find', '--limit', '0', 'deltaword']);
    assert.match(found, /\bold-9\b/, `got ${found}, want old-9`);
    const cwd = withDatabase(store.imported.db, (opened) => opened.prepare("SELECT cwd FROM sessions WHERE id = 'old-9'").get().cwd);
    assert.equal(cwd, directory, `got cwd ${cwd}, want ${directory}`);
  }
});

When(prefix + 'I time the export of the delta from each store', stepLimit, function () {
  for (const store of this.stores) {
    store.exported = best(5, 150, () => timed(this.deltaMade, store.imported.db, ['sessions', 'export', '--since', String(this.deltaSince)]));
  }
});

Then(prefix + 'each export holds exactly the {int} delta sessions and takes at most {int} ms', function (count, budget) {
  const want = [...numbered('new', count / 2), ...numbered('old', count / 2)].sort();
  for (const store of this.stores) {
    within(store.exported, budget, `the delta export from ${store.count} sessions`);
    const got = JSON.parse(store.exported.out).map((row) => row.id).sort();
    assert.deepEqual(got, want);
  }
});

Given(prefix + 'a pulled remote catalog of {int} sessions with {int} new and {int} changed sessions since', stepLimit, function (count, added, changed) {
  const made = fixture(this);
  const remote = path.join(made.root, 'remote.db');
  const local = path.join(made.root, 'local.db');
  fs.mkdirSync(path.join(made.home, '.config', 'relajo'), { recursive: true });
  fs.writeFileSync(path.join(made.home, '.config', 'relajo', 'config.toml'), '[hosts.host-b]\nssh = "user@host-b"\n');
  fs.writeFileSync(path.join(made.bin, 'ssh'),
    `#!/bin/sh\nfor last; do :; done\neval "set -- $last"\nshift\nexec '${made.rel}' --db '${remote}' "$@"\n`, { mode: 0o755 });
  const mark = Math.floor(Date.now() / 1000) - 1000;
  const old = mark - 100000;
  rel(made, remote, ['sessions', 'import'], JSON.stringify([{ id: 'mark', harness: 'claude', host: 'host-b' }]));
  withDatabase(remote, (opened) => opened.prepare('UPDATE sessions SET updated_at = ?').run(mark));
  const first = rel(made, local, ['sessions', 'sync', 'host-b', '--pull']);
  assert.match(first, /pulled=1\b/, `got ${first}, want pulled=1`);
  seed(local, (opened) => {
    insertSessions(opened, numbered('old', count), () => old, longText);
    indexSessions(opened);
  });
  seed(remote, (opened) => {
    insertSessions(opened, numbered('old', count), () => old, longText);
    insertSessions(opened, numbered('old', changed), (index) => mark + 1 + index, 'deltaword changed');
    insertSessions(opened, numbered('new', added), (index) => mark + 1 + changed + index, 'deltaword added');
    opened.exec('DELETE FROM sessions_fts');
    indexSessions(opened);
    opened.prepare('INSERT INTO session_aliases (name, session_id, updated_at, cleared) VALUES (?, ?, ?, 0)')
      .run('delta-alias', 'old-0', BigInt(Date.now()) * 1000000n);
  });
  this.pull = { made, local, added, changed };
});

When(prefix + 'I time an incremental pull', stepLimit, function () {
  const { made, local } = this.pull;
  this.pull.result = best(3, 500, (index) => {
    const db = `${local}.${index}`;
    copyDatabase(local, db);
    return timed(made, db, ['sessions', 'sync', 'host-b', '--pull']);
  });
});

Then(prefix + 'the pull reports {int} pulled sessions within {int} ms', function (count, budget) {
  const { result } = this.pull;
  within(result, budget, 'the incremental pull');
  assert.match(result.out, new RegExp(`pulled=${count}\\b`), `got ${result.out}, want pulled=${count}`);
});

Then(prefix + 'this machine holds the new sessions, the changed summaries and the new alias', function () {
  const { result, added, changed } = this.pull;
  withDatabase(result.db, (opened) => {
    const holding = opened.prepare("SELECT COUNT(*) AS n FROM sessions WHERE summary LIKE 'deltaword %'").get().n;
    assert.equal(holding, added + changed, `got ${holding} sessions from the delta, want ${added + changed}`);
    const alias = opened.prepare("SELECT session_id FROM session_aliases WHERE name = 'delta-alias'").get();
    assert.equal(alias?.session_id, 'old-0', `got alias target ${alias?.session_id}, want old-0`);
  });
});

When(prefix + 'I pull again', stepLimit, function () {
  this.pull.again = timed(this.pull.made, this.pull.result.db, ['sessions', 'sync', 'host-b', '--pull']);
});

Then(prefix + 'that pull transfers only {int} session, the newest one already pulled', function (count) {
  const { again } = this.pull;
  assert.equal(again.status, 0, `got ${again.failure}, want success`);
  assert.match(again.out, new RegExp(`pulled=${count}\\b`), `got ${again.out}, want pulled=${count}`);
});
