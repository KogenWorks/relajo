const { Given, When, Then, After, BeforeAll, AfterAll } = require('@cucumber/cucumber');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const { spawnSync } = require('node:child_process');
const { DatabaseSync } = require('node:sqlite');

let buildDir;
let relBinary;

BeforeAll({ timeout: 600000 }, function () {
  buildDir = fs.mkdtempSync(path.join(os.tmpdir(), 'rel-find-limit-bin-'));
  relBinary = path.join(buildDir, 'rel');
  const built = spawnSync('go', ['build', '-o', relBinary, './cmd/rel'], { encoding: 'utf8' });
  assert.equal(built.status, 0, built.stderr);
});

AfterAll(function () {
  fs.rmSync(buildDir, { recursive: true, force: true });
});

After(function () {
  if (this.findFtsLimit) {
    fs.rmSync(this.findFtsLimit.root, { recursive: true, force: true });
  }
});

function runRel(world, args) {
  const result = spawnSync(relBinary, ['--db', world.db, ...args], {
    cwd: world.root,
    env: { HOME: world.root, PATH: '/usr/bin:/bin' },
    encoding: 'utf8',
    timeout: 30000,
    maxBuffer: 16 * 1024 * 1024,
  });
  assert.equal(result.status, 0, `rel ${args.join(' ')} failed: ${result.stderr}\n${result.stdout}`);
  return result.stdout;
}

function withDB(world, fn) {
  const db = new DatabaseSync(world.db);
  try {
    db.exec('PRAGMA busy_timeout = 10000');
    fn(db);
  } finally {
    db.close();
  }
}

const matchID = (n) => `match-${String(n).padStart(2, '0')}`;

Given('an existing catalog of {int} sessions where {int} carry the pointer {string} and {string}', { timeout: 60000 }, function (total, matches, first, second) {
  const root = fs.mkdtempSync(path.join(os.tmpdir(), 'rel-find-limit-'));
  const world = { root, db: path.join(root, 'rel.db') };
  this.findFtsLimit = world;
  runRel(world, ['sessions', 'list']);
  withDB(world, (db) => {
    const insert = db.prepare(`
      INSERT INTO sessions (id, harness, host, pointers_json, created_at, updated_at)
      VALUES (?, 'claude', 'local', ?, ?, ?)
    `);
    const index = db.prepare(`
      INSERT INTO sessions_fts (id, harness, host, cwd, kind, outcome, first_prompt, summary, pointers, family, model)
      VALUES (?, 'claude', 'local', '', '', '', '', '', ?, '', '')
    `);
    const add = (id, pointers, at) => {
      insert.run(id, JSON.stringify(pointers), at, at);
      index.run(id, pointers.join(' '));
    };
    db.exec('BEGIN');
    for (let i = 1; i <= matches; i++) add(matchID(i), [first, second], 1700000000 + i);
    for (let i = matches; i < total; i++) add(`other-${i}`, [`commit:other${i}`], 1700000000 + i);
    db.exec('PRAGMA user_version = 0');
    db.exec('COMMIT');
  });
  runRel(world, ['sessions', 'find', 'nothing-matches-this']);
});

Given('the rows outside the search result are made unreadable', function () {
  withDB(this.findFtsLimit, (db) => {
    db.exec("UPDATE sessions SET pointers_json = '{' WHERE id LIKE 'other-%'");
    db.exec("UPDATE sessions SET created_at = 'not-a-time' WHERE id IN ('match-01', 'match-02', 'match-03', 'match-04')");
  });
});

When('I search the large catalog for {string}', function (query) {
  this.findFtsLimit.output = runRel(this.findFtsLimit, ['sessions', 'find', query]);
});

When('I search the large catalog for {string} with --full', function (query) {
  this.findFtsLimit.output = runRel(this.findFtsLimit, ['sessions', 'find', query, '--full']);
});

function shownIDs(output) {
  return output.split('\n').filter((line) => line.includes(':0:0: note: ')).map((line) => line.split(':0:0: note: ')[0]);
}

Then('the search shows the {int} newest pointer matches out of {int}', function (shown, total) {
  const { output } = this.findFtsLimit;
  assert.deepStrictEqual(shownIDs(output), Array.from({ length: shown }, (_, i) => matchID(total - i)), output);
  assert.ok(output.includes(`showing ${shown} of ${total} sessions`), `missing truncation warning in:\n${output}`);
});

Then('the search shows all {int} pointer matches without a truncation warning', function (total) {
  const { output } = this.findFtsLimit;
  assert.deepStrictEqual(shownIDs(output), Array.from({ length: total }, (_, i) => matchID(total - i)), output);
  assert.ok(!output.includes('warning:'), output);
});
