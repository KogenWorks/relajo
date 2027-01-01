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
  buildDir = fs.mkdtempSync(path.join(os.tmpdir(), 'rel-fast-list-bin-'));
  relBinary = path.join(buildDir, 'rel');
  const built = spawnSync('go', ['build', '-o', relBinary, './cmd/rel'], { encoding: 'utf8' });
  assert.equal(built.status, 0, built.stderr);
});

AfterAll(function () {
  fs.rmSync(buildDir, { recursive: true, force: true });
});

After(function () {
  if (this.fastSessionsList) {
    fs.rmSync(this.fastSessionsList.root, { recursive: true, force: true });
  }
});

function initWorld(context) {
  const root = fs.mkdtempSync(path.join(os.tmpdir(), 'rel-fast-list-'));
  const home = path.join(root, 'home');
  fs.mkdirSync(home, { recursive: true });
  const world = {
    root,
    home,
    db: path.join(root, 'rel.db'),
  };
  context.fastSessionsList = world;
  return world;
}

function runRel(world, args) {
  const started = Date.now();
  const result = spawnSync(relBinary, ['--db', world.db, ...args], {
    cwd: world.root,
    env: { HOME: world.home, PATH: '/usr/bin:/bin' },
    encoding: 'utf8',
    timeout: 20000,
  });
  assert.equal(result.status, 0, `rel ${args.join(' ')} failed: ${result.stderr}\n${result.stdout}`);
  return { stdout: result.stdout, stderr: result.stderr, ms: Date.now() - started };
}

function callMCP(world, toolName, toolArgs) {
  const req = [
    JSON.stringify({ jsonrpc: '2.0', id: 1, method: 'initialize', params: { protocolVersion: '2024-11-05', capabilities: {}, clientInfo: { name: 'test', version: '1' } } }),
    JSON.stringify({ jsonrpc: '2.0', id: 2, method: 'tools/call', params: { name: toolName, arguments: toolArgs } }),
  ].join('\n') + '\n';
  const result = spawnSync(relBinary, ['--db', world.db, 'mcp'], {
    cwd: world.root,
    env: { HOME: world.home, PATH: '/usr/bin:/bin' },
    input: req,
    encoding: 'utf8',
    timeout: 20000,
  });
  assert.equal(result.status, 0, `rel mcp failed: ${result.stderr}\n${result.stdout}`);
  const replies = result.stdout.trim().split('\n').map((line) => JSON.parse(line));
  const callReply = replies.find((entry) => entry.id === 2);
  assert.ok(callReply && callReply.result, `missing tool reply in ${result.stdout}`);
  assert.ok(!callReply.result.isError, `tool error: ${JSON.stringify(callReply.result)}`);
  return callReply.result.content[0].text;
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

Given('a catalog with {int} sessions created through rel', function (count) {
  const world = initWorld(this);
  runRel(world, ['sessions', 'list']);
  const base = 1700000000;
  withDB(world, (db) => {
    db.exec('BEGIN');
    const insert = db.prepare(`
      INSERT INTO sessions (
        id, namespace, harness, host, state, cwd, first_prompt,
        started_at, last_entry_at, last_activity_at, created_at, updated_at
      ) VALUES (?, 'default', 'claude', 'local', 'idle', '/work', ?, ?, ?, ?, ?, ?)
    `);
    for (let i = 0; i < count; i++) {
      const ts = base + i;
      const activity = i % 10 === 0 ? base + count + i : ts;
      insert.run(`s-${String(i).padStart(5, '0')}`, `prompt ${i}`, ts, ts, activity, ts, activity);
    }
    db.exec('COMMIT');
  });
});

When('I list sessions with the default limit', function () {
  this.fastSessionsList.listResult = runRel(this.fastSessionsList, ['sessions', 'list']);
});

Then('the list output returns {int} session rows and indicates {int} total sessions', function (shown, total) {
  const out = this.fastSessionsList.listResult.stdout;
  const noteLines = out.trim().split('\n').filter((line) => line.includes(': note:'));
  assert.equal(noteLines.length, shown, `got ${noteLines.length} rows in:\n${out}`);
  assert.ok(out.includes(`showing ${shown} of ${total} sessions`), `missing truncation warning in:\n${out}`);
});

Then('the catalog database indexes both created-at and last-seen ordering without a temporary sort', function () {
  withDB(this.fastSessionsList, (db) => {
    const createdPlan = db.prepare('EXPLAIN QUERY PLAN SELECT id FROM sessions ORDER BY created_at ASC, rowid ASC LIMIT 20').all();
    const createdDetail = createdPlan.map((row) => row.detail).join('\n');
    assert.ok(createdDetail.includes('USING INDEX idx_sessions_created_at'), `got created plan: ${createdDetail}`);
    assert.ok(!createdDetail.includes('TEMP B-TREE'), `unexpected temp sort in created plan: ${createdDetail}`);

    const recentPlan = db.prepare('EXPLAIN QUERY PLAN SELECT id FROM sessions ORDER BY MAX(last_activity_at, last_entry_at, started_at, created_at) DESC, created_at ASC, rowid ASC LIMIT 20').all();
    const recentDetail = recentPlan.map((row) => row.detail).join('\n');
    assert.ok(recentDetail.includes('USING INDEX idx_sessions_last_seen'), `got recent plan: ${recentDetail}`);
    assert.ok(!recentDetail.includes('TEMP B-TREE'), `unexpected temp sort in recent plan: ${recentDetail}`);
  });
});

Given('a catalog with older sessions, recent sessions, and tied last-seen timestamps', function () {
  const world = initWorld(this);
  runRel(world, ['sessions', 'list']);
  const base = 1700000000;
  const rows = [
    ['oldest', base + 1, base + 1],
    ['second-oldest', base + 2, base + 2],
    ['tie-early-created', base + 10, base + 500],
    ['tie-late-created', base + 20, base + 500],
    ['newest-entry', base + 30, base + 900],
    ['second-newest', base + 40, base + 800],
    ['third-newest', base + 50, base + 700],
  ];
  withDB(world, (db) => {
    const insert = db.prepare(`
      INSERT INTO sessions (
        id, namespace, harness, host, state, cwd, first_prompt,
        started_at, last_entry_at, last_activity_at, created_at, updated_at
      ) VALUES (?, 'default', 'claude', 'local', 'idle', '/work', ?, ?, ?, ?, ?, ?)
    `);
    for (const [id, createdAt, lastSeenAt] of rows) {
      insert.run(id, `prompt ${id}`, createdAt, lastSeenAt, lastSeenAt, createdAt, lastSeenAt);
    }
  });
});

When('I call relajo_sessions with limit {int}', function (limit) {
  this.fastSessionsList.mcpText = callMCP(this.fastSessionsList, 'relajo_sessions', { limit });
});

Then('relajo_sessions returns the {int} most recently active sessions with stable tie-breaking', function (count) {
  const ids = this.fastSessionsList.mcpText.trim().split('\n').map((line) => line.split(' ')[0]);
  assert.equal(ids.length, count, this.fastSessionsList.mcpText);
  assert.deepStrictEqual(ids, [
    'newest-entry',
    'second-newest',
    'third-newest',
    'tie-early-created',
    'tie-late-created',
  ]);
});

When('I list sessions with limit {int} and json output', function (limit) {
  this.fastSessionsList.jsonResult = runRel(this.fastSessionsList, ['sessions', 'list', '--limit', String(limit), '--json']);
});

Then('the json list returns the first {int} sessions in creation order', function (count) {
  const entries = JSON.parse(this.fastSessionsList.jsonResult.stdout);
  assert.equal(entries.length, count);
  assert.deepStrictEqual(entries.map((entry) => entry.id), [
    'oldest',
    'second-oldest',
    'tie-early-created',
    'tie-late-created',
    'newest-entry',
  ]);
});
