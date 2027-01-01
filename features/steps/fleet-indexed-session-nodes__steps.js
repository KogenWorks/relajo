const { Given, When, Then, After } = require('@cucumber/cucumber');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const { spawnSync } = require('node:child_process');
const { DatabaseSync } = require('node:sqlite');

const hour = 60 * 60;
const day = 24 * hour;

After(function () {
  if (this.indexedFleet) fs.rmSync(this.indexedFleet.root, { recursive: true, force: true });
});

function rel(world, args, input = '') {
  const result = spawnSync(world.binary, ['--db', world.db, ...args], {
    cwd: world.root,
    env: { HOME: world.home, PATH: '/usr/bin:/bin' },
    encoding: 'utf8',
    input,
    timeout: 30000,
    maxBuffer: 16 * 1024 * 1024,
  });
  assert.equal(result.status, 0, `got rel ${args.join(' ')} ${result.error ?? ''}${result.stdout}${result.stderr}, want success`);
  return result.stdout;
}

function database(world, work) {
  const handle = new DatabaseSync(world.db);
  try {
    handle.exec('PRAGMA busy_timeout = 10000');
    return work(handle);
  } finally {
    handle.close();
  }
}

Given('a fleet history for indexed loading', { timeout: 600000 }, function () {
  const root = fs.mkdtempSync(path.join(os.tmpdir(), 'rel-indexed-fleet-'));
  const world = { root, home: path.join(root, 'home'), db: path.join(root, 'rel.db'), binary: path.join(root, 'rel') };
  this.indexedFleet = world;
  fs.mkdirSync(world.home);
  const built = spawnSync('go', ['build', '-o', world.binary, './cmd/rel'], { encoding: 'utf8' });
  assert.equal(built.status, 0, built.stderr);
  rel(world, ['sessions', 'list']);

  const now = Math.floor(Date.now() / 1000);
  database(world, (db) => {
    const session = db.prepare(`INSERT INTO sessions
      (id, harness, job_id, parent_session_id, state, started_at, last_activity_at, last_tool_at, created_at, updated_at)
      VALUES (?, 'claude', ?, ?, 'idle', ?, ?, ?, ?, ?)`);
    const add = (id, { job = '', parent = '', age = 60 * day, tool = 0 } = {}) =>
      session.run(id, job, parent, now - age, now - age, tool, now - age, now - age);
    const job = db.prepare(`INSERT INTO jobs
      (id, capability, command_json, cwd, status, parent_session_id, session_id, created_at, updated_at)
      VALUES (?, 'claude', '["true"]', '/', 'running', ?, ?, ?, ?)`);
    db.exec('BEGIN');
    add('grandparent-old');
    add('active-parent-old', { parent: 'grandparent-old' });
    add('active-session', { parent: 'active-parent-old', age: hour });
    add('tool-active-session', { age: 50 * day, tool: now - 60 });
    add('named-parent-old');
    add('named-session', { parent: 'named-parent-old' });
    add('job-parent-old');
    add('job-session-old');
    add('job-linked-old', { job: 'job-linked' });
    job.run('job-linked', 'job-parent-old', 'job-session-old', now - 60, now);
    for (let index = 0; index < 2000; index++) add(`history-${index}`);
    db.exec('COMMIT');
  });
  rel(world, ['sessions', 'alias', 'set', 'keeper', 'named-session']);
});

Given('a historical session record that cannot be loaded', function () {
  database(this.indexedFleet, (db) => db.prepare("UPDATE sessions SET pid = 'unreadable' WHERE id = 'history-1000'").run());
});

When('I take the default fleet view with the command and the tool', function () {
  const world = this.indexedFleet;
  world.text = rel(world, ['fleet']);
  const call = { jsonrpc: '2.0', id: 1, method: 'tools/call', params: { name: 'relajo_fleet', arguments: {} } };
  const reply = JSON.parse(rel(world, ['mcp'], `${JSON.stringify(call)}\n`).trim());
  assert.ok(reply.result && !reply.result.isError, `got ${JSON.stringify(reply)}, want a fleet result`);
  world.tool = reply.result.content[0].text;
});

function tree(output) {
  return output.slice(output.indexOf('tree:'))
    .split('\n')
    .filter((line) => /^\s+(session|job) /.test(line))
    .map((line) => line
      .replace(/ age=\S+/, '')
      .replace(/ host=\S+/, '')
      .replace(/^( +)/, (spaces) => '>'.repeat(spaces.length / 2)))
    .sort();
}

const displayed = [
  '>session grandparent-old role=orchestrator status=idle',
  '>>session active-parent-old role=orchestrator status=idle',
  '>>>session active-session role=interactive status=idle',
  '>session tool-active-session role=interactive status=idle',
  '>session named-parent-old role=orchestrator status=idle',
  '>>session named-session alias=keeper role=interactive status=idle',
  '>session job-parent-old role=orchestrator status=idle',
  '>>job job-linked role=worker capability=claude status=running',
  '>>>session job-session-old role=worker capability=claude status=idle',
  '>>>session job-linked-old role=worker capability=claude status=idle',
].sort();

Then('both default views show exactly the displayed sessions', function () {
  for (const output of [this.indexedFleet.text, this.indexedFleet.tool]) {
    assert.deepEqual(tree(output), displayed, `got ${output}, want ${displayed.join('\n')}`);
  }
});

Then('the full fleet view still shows every historical session', function () {
  const full = rel(this.indexedFleet, ['fleet', '--full']);
  const historical = tree(full).filter((line) => /session history-\d+ /.test(line));
  assert.equal(historical.length, 2000, `got ${historical.length} historical sessions, want 2000`);
});
