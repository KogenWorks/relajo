const { Given, When, Then, After, BeforeAll, AfterAll } = require('@cucumber/cucumber');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const { spawnSync } = require('node:child_process');
const { randomUUID } = require('node:crypto');
const { DatabaseSync } = require('node:sqlite');

let buildDir;
let relBinary;
let driverBinary;

BeforeAll({ timeout: 600000 }, function () {
  buildDir = fs.mkdtempSync(path.join(os.tmpdir(), 'rel-fts-delete-bin-'));
  relBinary = path.join(buildDir, 'rel');
  driverBinary = path.join(buildDir, 'driver');
  for (const [out, pkg] of [[relBinary, './cmd/rel'], [driverBinary, './features/steps/fast-hook-fts-delete__driver']]) {
    const built = spawnSync('go', ['build', '-o', out, pkg], { encoding: 'utf8' });
    assert.equal(built.status, 0, built.stderr);
  }
});

AfterAll(function () {
  fs.rmSync(buildDir, { recursive: true, force: true });
});

After(function () {
  if (this.ftsDelete) fs.rmSync(this.ftsDelete.root, { recursive: true, force: true });
});

function rel(world, args, input) {
  const result = spawnSync(relBinary, args, {
    cwd: world.root,
    env: { HOME: world.root, PATH: '/usr/bin:/bin', RELAJO_ROLE: 'direct' },
    input,
    encoding: 'utf8',
    timeout: 20000,
  });
  assert.equal(result.status, 0, `got exit ${result.status} from rel ${args.join(' ')}: ${result.stdout}${result.stderr}, want 0`);
}

function hook(world, event, session, cwd) {
  const payload = { session_id: session, cwd, tool_name: 'Bash', tool_input: { command: 'ls' }, tool_response: 'ok' };
  rel(world, ['--db', world.db, 'hook', 'run', event], JSON.stringify(payload));
}

function withDB(world, fn) {
  const db = new DatabaseSync(world.db);
  try {
    db.exec('PRAGMA busy_timeout = 10000');
    return fn(db);
  } finally {
    db.close();
  }
}

function searchRows(world, session) {
  return withDB(world, (db) => db.prepare('SELECT rowid AS row, cwd FROM sessions_fts WHERE id = ?').all(session));
}

function drive(world, args, timeout) {
  return spawnSync(driverBinary, [world.db, ...args], { cwd: world.root, env: { HOME: world.root, PATH: '/usr/bin:/bin' }, encoding: 'utf8', timeout });
}

Given('fast-hook-fts-delete: a database of {int} indexed sessions', { timeout: 60000 }, function (total) {
  const root = fs.mkdtempSync(path.join(os.tmpdir(), 'rel-fts-delete-'));
  const world = { root, db: path.join(root, 'rel.db') };
  this.ftsDelete = world;
  rel(world, ['--db', world.db, 'sessions', 'list']);
  const text = 'fix the flaky test in the runner package and report the result '.repeat(8);
  withDB(world, (db) => {
    const insert = db.prepare(`
      INSERT INTO sessions (id, harness, host, cwd, first_prompt, summary, created_at, updated_at)
      VALUES (?, 'claude', 'local', '/work/seed', ?, ?, 1700000000, 1700000000)
    `);
    db.exec('BEGIN');
    for (let i = 0; i < total; i++) insert.run(randomUUID(), text, text);
    db.exec(`
      INSERT INTO sessions_fts (id, harness, host, cwd, kind, outcome, first_prompt, summary, pointers, family, model)
      SELECT id, harness, host, cwd, kind, outcome, first_prompt, summary, '', family, model FROM sessions
    `);
    db.exec('COMMIT');
  });
});

When('fast-hook-fts-delete: hooks write the sessions {string} and {string} from {string} and then from {string}', { timeout: 60000 }, function (first, second, before, after) {
  const world = this.ftsDelete;
  for (const cwd of [before, after]) {
    for (const session of [first, second]) {
      hook(world, 'pre-tool-use', session, cwd);
      hook(world, 'post-tool-use', session, cwd);
    }
  }
});

Then('fast-hook-fts-delete: the session {string} has exactly one search row, with directory {string}', function (session, cwd) {
  const rows = searchRows(this.ftsDelete, session);
  assert.deepEqual(rows.map((r) => r.cwd), [cwd], `got search rows ${JSON.stringify(rows)} for ${session}, want one with ${cwd}`);
});

Then('fast-hook-fts-delete: another hook from {string} leaves the search row of {string} in place', { timeout: 60000 }, function (cwd, session) {
  const world = this.ftsDelete;
  const before = searchRows(world, session);
  hook(world, 'pre-tool-use', 'later-session', cwd);
  hook(world, 'pre-tool-use', session, cwd);
  assert.deepEqual(searchRows(world, session), before, `the search row of ${session} was rebuilt although nothing searchable changed`);
});

Then('fast-hook-fts-delete: a second search row of {string} is gone after its next hook from {string}', { timeout: 60000 }, function (session, cwd) {
  const world = this.ftsDelete;
  withDB(world, (db) => {
    db.prepare('INSERT INTO sessions_fts SELECT * FROM sessions_fts WHERE id = ?').run(session);
  });
  assert.equal(searchRows(world, session).length, 2, 'the second search row was not seeded');
  hook(world, 'pre-tool-use', session, cwd);
  const rows = searchRows(world, session);
  assert.deepEqual(rows.map((r) => r.cwd), [cwd], `got search rows ${JSON.stringify(rows)} for ${session}, want one with ${cwd}`);
});

Then('fast-hook-fts-delete: overlapping writes of the session {string} leave exactly one search row', { timeout: 100000 }, function (session) {
  const result = drive(this.ftsDelete, ['overlap', session], 90000);
  assert.equal(result.status, 0, `got exit ${result.status} signal ${result.signal} from overlapping writes of ${session}: ${result.stdout}${result.stderr}, want 0`);
});

Then('fast-hook-fts-delete: a {word} hook for the {word} session takes less than {int} ms', { timeout: 60000 }, function (event, kind, limit) {
  const result = drive(this.ftsDelete, [event, kind], 50000);
  assert.equal(result.status, 0, `got exit ${result.status} from the ${event} driver: ${result.stdout}${result.stderr}, want 0`);
  const milliseconds = Number(result.stdout.trim());
  assert.ok(milliseconds < limit, `got ${milliseconds} ms for a ${event} hook for the ${kind} session, want less than ${limit} ms`);
});
