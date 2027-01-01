const { Given, When, Then, After, BeforeAll, AfterAll } = require('@cucumber/cucumber');
const assert = require('assert');
const fs = require('fs');
const os = require('os');
const path = require('path');
const { spawnSync } = require('child_process');
const { DatabaseSync } = require('node:sqlite');

const maxBytes = 16 * 1024;

let buildDir;
let relBinary;

BeforeAll({ timeout: 600000 }, function () {
  buildDir = fs.mkdtempSync(path.join(os.tmpdir(), 'rel-bound-fleet-bin-'));
  relBinary = path.join(buildDir, 'rel');
  const built = spawnSync('go', ['build', '-o', relBinary, './cmd/rel'], { encoding: 'utf8' });
  assert.strictEqual(built.status, 0, built.stderr);
});

AfterAll(function () {
  fs.rmSync(buildDir, { recursive: true, force: true });
});

After(function () {
  if (this.boundFleetOutput) {
    fs.rmSync(this.boundFleetOutput.root, { recursive: true, force: true });
  }
});

function runRel(world, args) {
  const result = spawnSync(relBinary, args, {
    cwd: world.root,
    env: world.env,
    encoding: 'utf8',
    timeout: 30000,
    maxBuffer: 64 * 1024 * 1024,
  });
  assert.strictEqual(result.status, 0, `rel ${args.join(' ')}: ${result.error ?? ''}${result.stdout}${result.stderr}`);
  return result.stdout;
}

Given('a fleet database with {int} active jobs, {int} ended jobs, and {int} historical sessions', function (activeCount, endedCount, sessionCount) {
  const root = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), 'rel-bound-fleet-')));
  const home = path.join(root, 'home');
  const db = path.join(root, 'relajo.db');
  fs.mkdirSync(path.join(home, '.config', 'relajo'), { recursive: true });
  fs.writeFileSync(path.join(home, '.config', 'relajo', 'config.toml'), `db = "${db}"\n[tiers.cheap]\nharness = "claude"\nmodel = "stub-claude-model"\neffort = "medium"\n`);
  const world = {
    root,
    home,
    db,
    env: { HOME: home, PATH: '/usr/bin:/bin' },
    activeCount,
    endedCount,
    sessionCount,
  };
  this.boundFleetOutput = world;
  runRel(world, ['capability', 'add', 'claude', '--max', '4']);
  const now = Math.floor(Date.now() / 1000);
  const database = new DatabaseSync(db);
  try {
    database.exec('PRAGMA busy_timeout = 10000');
    database.exec('BEGIN');
    const insertJob = database.prepare(`INSERT INTO jobs
      (id, capability, command_json, cwd, status, tier, created_at, finished_at, updated_at)
      VALUES (?, 'claude', '["true"]', '/', ?, 'cheap', ?, ?, ?)`);
    for (let i = 0; i < activeCount; i++) {
      insertJob.run(`bound-active-${String(i).padStart(3, '0')}`, 'running', now - i, null, now - i);
    }
    for (let i = 0; i < endedCount; i++) {
      insertJob.run(`bound-ended-${String(i).padStart(3, '0')}`, 'finished', now - 500 - i, now - 400 - i, now - 400 - i);
    }
    const insertSession = database.prepare(`INSERT INTO sessions
      (id, harness, state, started_at, last_entry_at, last_activity_at, created_at, updated_at)
      VALUES (?, 'claude', 'idle', ?, ?, ?, ?, ?)`);
    for (let i = 0; i < sessionCount; i++) {
      const ts = now - 86400 * 10 - i;
      insertSession.run(`bound-hist-${String(i).padStart(3, '0')}`, ts, ts, ts, ts, ts);
    }
    database.exec('COMMIT');
  } finally {
    database.close();
  }
});

When('I run rel fleet and rel fleet --jsonl without --full', function () {
  const world = this.boundFleetOutput;
  world.text = runRel(world, ['fleet']);
  world.jsonl = runRel(world, ['fleet', '--jsonl']);
});

Then('both outputs are strictly under {int} bytes', function (limit) {
  const world = this.boundFleetOutput;
  assert.ok(Buffer.byteLength(world.text, 'utf8') < limit, `got text ${Buffer.byteLength(world.text, 'utf8')} bytes, want < ${limit}`);
  assert.ok(Buffer.byteLength(world.jsonl, 'utf8') < limit, `got jsonl ${Buffer.byteLength(world.jsonl, 'utf8')} bytes, want < ${limit}`);
  assert.strictEqual(limit, maxBytes);
});

Then('both outputs indicate that nodes were omitted', function () {
  const world = this.boundFleetOutput;
  assert.match(world.text, /truncated: omitted \d+ nodes/);
  const records = world.jsonl.trim().split('\n').map((line) => JSON.parse(line));
  const truncated = records.find((entry) => entry.type === 'truncated');
  assert.ok(truncated && truncated.omitted > 0, `expected truncated record in ${world.jsonl}`);
});

When('I run rel fleet --full and rel fleet --jsonl --full', function () {
  const world = this.boundFleetOutput;
  world.fullText = runRel(world, ['fleet', '--full']);
  world.fullJsonl = runRel(world, ['fleet', '--jsonl', '--full']);
});

Then('both outputs contain all {int} seeded nodes', function (expected) {
  const world = this.boundFleetOutput;
  const textNodeLines = world.fullText.split('\n').filter((line) => /^\s+(?:job|session) bound-/.test(line));
  assert.strictEqual(textNodeLines.length, expected, `got ${textNodeLines.length} text nodes, want ${expected}`);
  const records = world.fullJsonl.trim().split('\n').map((line) => JSON.parse(line));
  const nodes = records.filter((entry) => entry.type === 'job' || entry.type === 'session');
  assert.strictEqual(nodes.length, expected, `got ${nodes.length} jsonl nodes, want ${expected}`);
});

Then('neither output indicates truncation', function () {
  const world = this.boundFleetOutput;
  assert.ok(!world.fullText.includes('truncated:'), world.fullText.slice(-500));
  const records = world.fullJsonl.trim().split('\n').map((line) => JSON.parse(line));
  assert.ok(!records.some((entry) => entry.type === 'truncated'), 'unexpected truncated record in full jsonl');
});
