const { Given, When, Then, After, BeforeAll, AfterAll } = require('@cucumber/cucumber');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const { spawnSync } = require('node:child_process');
const { DatabaseSync } = require('node:sqlite');

const day = 24 * 60 * 60;
const rapidMilliseconds = 8000;

let buildDir;
let relBinary;

BeforeAll({ timeout: 600000 }, function () {
  buildDir = fs.mkdtempSync(path.join(os.tmpdir(), 'rel-speed-bin-'));
  relBinary = path.join(buildDir, 'rel');
  const built = spawnSync('go', ['build', '-o', relBinary, './cmd/rel'], { encoding: 'utf8' });
  assert.equal(built.status, 0, built.stderr);
});

AfterAll(function () {
  fs.rmSync(buildDir, { recursive: true, force: true });
});

After(function () {
  if (this.speed) fs.rmSync(this.speed.root, { recursive: true, force: true });
});

const now = () => Math.floor(Date.now() / 1000);

function rel(world, ...args) {
  const started = Date.now();
  const result = spawnSync(relBinary, ['--db', world.db, ...args], {
    cwd: world.root,
    env: { HOME: world.home, PATH: '/usr/bin:/bin' },
    encoding: 'utf8',
    timeout: 20000,
  });
  assert.equal(result.status, 0, `got rel ${args.join(' ')} ${result.error ?? ''}${result.stdout}${result.stderr}, want success`);
  return { output: result.stdout, milliseconds: Date.now() - started };
}

function store(context) {
  if (!context.speed) {
    const root = fs.mkdtempSync(path.join(os.tmpdir(), 'rel-speed-'));
    context.speed = { root, home: path.join(root, 'home'), db: path.join(root, 'rel.db') };
    fs.mkdirSync(context.speed.home);
    rel(context.speed, 'sessions', 'list');
  }
  return context.speed;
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

function addSession(world, session) {
  const active = now() - (session.age ?? 60);
  database(world, (db) => db.prepare(`INSERT INTO sessions
    (id, harness, transcript, job_id, state, last_action, started_at, last_entry_at, last_activity_at, started_by_rel, exited_at, created_at, updated_at)
    VALUES (?, 'claude', ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`)
    .run(session.id, session.transcript ?? '', session.job ?? '', session.state ?? 'idle', session.action ?? '',
      active, active, active, session.byRel ? 1 : 0, session.exited ? active : null, active, active));
}

function writeTranscript(file, records) {
  fs.mkdirSync(path.dirname(file), { recursive: true });
  fs.writeFileSync(file, records.map((record) => `${JSON.stringify(record)}\n`).join(''));
}

function toolCall(name) {
  const timestamp = new Date().toISOString();
  return [
    { type: 'assistant', timestamp, message: { content: [{ type: 'tool_use', id: 'call-1', name, input: { file_path: 'a.go' } }] } },
    { type: 'user', timestamp, message: { content: [{ type: 'tool_result', tool_use_id: 'call-1', content: 'ok' }] } },
  ];
}

Given('a store with inactive sessions whose recorded transcripts cannot be read', function () {
  const world = store(this);
  for (let index = 0; index < 5; index++) {
    const transcript = path.join(world.root, `stale-${index}.jsonl`);
    assert.equal(spawnSync('mkfifo', [transcript]).status, 0);
    addSession(world, { id: `stale-${index}`, transcript, age: 60 * day, state: 'working' });
  }
});

Given('an inactive session without a recorded transcript that has a transcript file on disk', function () {
  const world = store(this);
  addSession(world, { id: 'unrecorded', age: 60 * day, action: 'StoredAction' });
  writeTranscript(path.join(world.home, '.claude', 'projects', 'repo', 'unrecorded.jsonl'), toolCall('Edit'));
});

When('I list sessions and take the fleet snapshot', { timeout: 60000 }, function () {
  const world = this.speed;
  world.list = rel(world, 'sessions', 'list');
  world.fleet = rel(world, 'fleet', '--jsonl');
});

Then('both listing calls answer rapidly', function () {
  for (const call of [this.speed.list, this.speed.fleet]) {
    assert.ok(call.milliseconds < rapidMilliseconds, `got ${call.milliseconds}ms, want under ${rapidMilliseconds}ms`);
  }
});

function lineOf(output, id) {
  const line = output.split('\n').find((candidate) => candidate.includes(`${id}:`));
  assert.ok(line, `got ${output}, want a line for ${id}`);
  return line;
}

Then('the listing shows the unrecorded session from stored state only', function () {
  const line = lineOf(this.speed.list.output, 'unrecorded');
  assert.match(line, /state=idle .*last_action=StoredAction/);
});

Then('no transcript path was added to the store', function () {
  const row = database(this.speed, (db) => db.prepare("SELECT transcript FROM sessions WHERE id = 'unrecorded'").get());
  assert.equal(row.transcript, '', `got transcript ${row.transcript}, want none`);
});

Given('a store created by rel', function () {
  store(this);
});

Then('every frequent session, job and message query uses a secondary index', function () {
  const queries = [
    "SELECT * FROM sessions WHERE state = 'idle' AND host = 'h'",
    "SELECT * FROM sessions WHERE host = 'h'",
    "SELECT * FROM sessions WHERE job_id = 'j'",
    "SELECT * FROM sessions WHERE parent_session_id = 'p'",
    "SELECT * FROM jobs WHERE status = 'running' AND host = '' AND lease_expires_at < 1",
    "SELECT * FROM messages WHERE session_id = 's' AND delivered_at IS NULL",
  ];
  database(this.speed, (db) => {
    for (const query of queries) {
      const plan = db.prepare(`EXPLAIN QUERY PLAN ${query}`).all().map((row) => row.detail).join('; ');
      assert.match(plan, /SEARCH \w+ USING (COVERING )?INDEX idx_/, `got plan ${plan} for ${query}, want a secondary index`);
    }
  });
});

When('another process holds an uncommitted write transaction', { timeout: 60000 }, function () {
  const world = this.speed;
  addSession(world, { id: 'committed' });
  const writer = new DatabaseSync(world.db);
  try {
    writer.exec('BEGIN IMMEDIATE');
    writer.prepare("INSERT INTO sessions (id, harness, created_at, updated_at) VALUES ('uncommitted', 'claude', ?, ?)").run(now(), now());
    world.list = rel(world, 'sessions', 'list');
    world.fleet = rel(world, 'fleet', '--local');
    writer.exec('ROLLBACK');
  } finally {
    writer.close();
  }
});

Then('listing sessions and the local fleet answer rapidly with the committed state', function () {
  for (const call of [this.speed.list, this.speed.fleet]) {
    assert.ok(call.milliseconds < 4000, `got ${call.milliseconds}ms, want no wait for the writer`);
    assert.ok(call.output.includes('committed') && !call.output.includes('uncommitted'), `got ${call.output}`);
  }
});

Given('a store with an active worker, a finished rel session and an aliased inactive session', function () {
  const world = store(this);
  rel(world, 'capability', 'add', 'claude', '--max', '3');
  const transcript = (id) => {
    const file = path.join(world.root, `${id}.jsonl`);
    writeTranscript(file, toolCall('Edit'));
    return file;
  };
  database(world, (db) => db.prepare(`INSERT INTO jobs
    (id, capability, command_json, cwd, status, created_at, updated_at)
    VALUES ('job-active', 'claude', '["true"]', '/', 'running', ?, ?)`).run(now(), now()));
  addSession(world, { id: 'active-worker', job: 'job-active', transcript: transcript('active-worker') });
  addSession(world, { id: 'finished-old', byRel: true, exited: true, age: 60 * day, transcript: transcript('finished-old') });
  addSession(world, { id: 'aliased-old', age: 60 * day, state: 'working' });
  rel(world, 'sessions', 'alias', 'set', 'keeper', 'aliased-old');
});

Then('the listing reports their current state and metadata', function () {
  const { output } = this.speed.list;
  assert.match(lineOf(output, 'active-worker'), /state=working .*last_action=Edit .*job=job-active/);
  assert.match(lineOf(output, 'finished-old'), /state=ended /);
  assert.match(lineOf(output, 'aliased-old'), /state=idle .*alias=keeper/);
});

Then('the fleet snapshot reports the running job count and session states', function () {
  const records = this.speed.fleet.output.trim().split('\n').map((line) => JSON.parse(line));
  const host = records.find((record) => record.type === 'host');
  assert.deepEqual(host.capabilities, [{ name: 'claude', used: 1, max: 3 }]);
  const byId = (id) => records.find((record) => record.id === id);
  assert.equal(byId('active-worker').status, 'working');
  assert.equal(byId('aliased-old').status, 'idle');
  assert.equal(byId('aliased-old').alias, 'keeper');
  assert.equal(byId('job-active').status, 'running');
});
