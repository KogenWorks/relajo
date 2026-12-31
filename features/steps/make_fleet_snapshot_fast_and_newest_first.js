const { Given, When, Then, After, BeforeAll, AfterAll } = require('@cucumber/cucumber');
const assert = require('assert');
const fs = require('fs');
const os = require('os');
const path = require('path');
const { spawnSync } = require('child_process');
const { DatabaseSync } = require('node:sqlite');

const minute = 60;
const hour = 60 * minute;
const day = 24 * hour;
const rapidMilliseconds = 8000;

let buildDir;
let relBinary;

BeforeAll({ timeout: 600000 }, function () {
  buildDir = fs.mkdtempSync(path.join(os.tmpdir(), 'rel-newest-bin-'));
  relBinary = path.join(buildDir, 'rel');
  const built = spawnSync('go', ['build', '-o', relBinary, './cmd/rel'], { encoding: 'utf8' });
  assert.strictEqual(built.status, 0, built.stderr);
});

AfterAll(function () {
  fs.rmSync(buildDir, { recursive: true, force: true });
});

After(function () {
  if (this.newestFleet) fs.rmSync(this.newestFleet.root, { recursive: true, force: true });
});

function seconds() {
  return Math.floor(Date.now() / 1000);
}

function machine(root, name, config) {
  const dir = path.join(root, name);
  const home = path.join(dir, 'home');
  const bin = path.join(dir, 'bin');
  const db = path.join(dir, 'relajo.db');
  fs.mkdirSync(path.join(home, '.config', 'relajo'), { recursive: true });
  fs.mkdirSync(bin, { recursive: true });
  fs.writeFileSync(path.join(home, '.config', 'relajo', 'config.toml'), `db = "${db}"\n${config}`);
  fs.symlinkSync(relBinary, path.join(bin, 'rel'));
  return { dir, home, bin, db, env: { HOME: home, PATH: `${bin}:/usr/bin:/bin` } };
}

function createWorld(context, config) {
  const root = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), 'rel-newest-')));
  const world = { root, local: machine(root, 'local', config) };
  context.newestFleet = world;
  return world;
}

function rel(on, args, input = '', timeout = 30000) {
  return spawnSync(relBinary, args, { cwd: on.dir, env: on.env, encoding: 'utf8', input, timeout, maxBuffer: 64 * 1024 * 1024 });
}

function ok(on, args, input, timeout) {
  const result = rel(on, args, input, timeout);
  assert.strictEqual(result.status, 0, `rel ${args.join(' ')}: ${result.error ?? ''}${result.stdout}${result.stderr}`);
  return result.stdout;
}

function seed(on, work) {
  const database = new DatabaseSync(on.db);
  try {
    database.exec('PRAGMA busy_timeout = 10000');
    database.exec('BEGIN');
    work(database);
    database.exec('COMMIT');
  } finally {
    database.close();
  }
}

function addSession(database, session) {
  const now = seconds();
  const active = now - (session.idle ?? session.age);
  database.prepare(`INSERT INTO sessions
    (id, harness, transcript, parent_session_id, state, started_at, last_entry_at, last_activity_at, exited_at, created_at, updated_at)
    VALUES (?, 'claude', ?, ?, ?, ?, ?, ?, ?, ?, ?)`)
    .run(session.id, session.transcript ?? '', session.parent ?? '', session.state ?? 'idle',
      now - session.age, active, active, session.exited ? active : null, session.imported ?? now - session.age, now);
}

function addJob(database, job) {
  const now = seconds();
  const ended = job.status === 'finished';
  database.prepare(`INSERT INTO jobs
    (id, capability, command_json, cwd, status, parent_session_id, tier, created_at, finished_at, updated_at)
    VALUES (?, 'claude', '["true"]', '/', ?, ?, 'cheap', ?, ?, ?)`)
    .run(job.id, job.status, job.parent, now - job.age, ended ? now - job.age + 1 : null, now);
}

function writeTranscript(file, age) {
  fs.writeFileSync(file, `${JSON.stringify({ type: 'user', timestamp: new Date(Date.now() - age * 1000).toISOString(), message: { content: 'work' } })}\n`);
}

const tierConfig = '[tiers.cheap]\nharness = "claude"\nmodel = "stub-claude-model"\neffort = "medium"\n';

Given('a catalog of {int} recently imported but long inactive sessions with transcripts', { timeout: 60000 }, function (count) {
  const world = createWorld(this, tierConfig);
  ok(world.local, ['capability', 'add', 'claude', '--max', '2']);
  const transcripts = path.join(world.local.home, '.claude', 'projects', 'history');
  fs.mkdirSync(transcripts, { recursive: true });
  const unreadable = 20;
  const files = Array.from({ length: count }, (_, index) => path.join(transcripts, `stale-${index}.jsonl`));
  const pipes = spawnSync('mkfifo', files.slice(0, unreadable), { encoding: 'utf8' });
  assert.strictEqual(pipes.status, 0, pipes.stderr);
  for (const file of files.slice(unreadable)) writeTranscript(file, 60 * day);
  seed(world.local, (database) => {
    files.forEach((transcript, index) => addSession(database, {
      id: `stale-${index}`,
      transcript,
      parent: index % 2 ? `stale-${index - 1}` : '',
      state: index % 3 ? 'idle' : 'working',
      age: 60 * day + index,
      imported: seconds(),
    }));
  });
});

Given('recently active sessions and jobs of different ages', function () {
  const { local } = this.newestFleet;
  seed(local, (database) => {
    addSession(database, { id: 'older-orchestrator', age: 5 * hour, idle: minute });
    addSession(database, { id: 'newer-orchestrator', age: 10 * minute });
    addSession(database, { id: 'ended-recently', age: 2 * hour, state: 'ended', exited: true });
    addSession(database, { id: 'older-child', parent: 'older-orchestrator', age: 3 * hour, idle: minute });
    addSession(database, { id: 'newer-child', parent: 'older-orchestrator', age: 30 * minute });
    addJob(database, { id: 'job-old-queued', status: 'queued', parent: 'older-orchestrator', age: 4 * hour });
    addJob(database, { id: 'job-new-running', status: 'running', parent: 'older-orchestrator', age: 5 * minute });
    addJob(database, { id: 'job-middle-finished', status: 'finished', parent: 'older-orchestrator', age: hour });
  });
});

Given('a fleet with a reachable host, an unreachable host, a seeded meter and nested work', function () {
  const world = createWorld(this, [
    tierConfig,
    '[hosts.farbox]\nssh = "bot@farbox"\ncapabilities = ["ollama"]\n',
    '[hosts.downbox]\nssh = "bot@downbox"\ncapabilities = ["ollama"]\n',
  ].join(''));
  const remote = machine(world.root, 'remote', '');
  fs.writeFileSync(path.join(world.local.bin, 'ssh'), `#!/bin/sh
case "$*" in *" -O "*) exit 1 ;; esac
while [ "$1" = "-o" ]; do shift 2; done
[ "$1" = "bot@farbox" ] || { echo "connection refused" >&2; exit 255; }
shift
cd "${remote.dir}" && HOME="${remote.home}" PATH="${remote.env.PATH}" exec sh -c "$*"
`, { mode: 0o755 });
  ok(world.local, ['capability', 'add', 'claude', '--max', '2']);
  ok(remote, ['capability', 'add', 'ollama', '--max', '3']);
  seed(remote, (database) => addSession(database, { id: 'remote-child', parent: 'top', age: 20 * minute }));
  seed(world.local, (database) => {
    addSession(database, { id: 'top', age: hour, idle: minute });
    addSession(database, { id: 'middle', parent: 'top', age: 30 * minute });
    addJob(database, { id: 'job-nested', status: 'running', parent: 'middle', age: 5 * minute });
    database.prepare(`INSERT INTO usage_readings (account, harness, window_name, remaining_fraction, reset_at, read_at)
      VALUES ('claude', 'claude', 'five_hour', 0.7, ?, ?)`).run(seconds() + hour, seconds());
  });
});

When('I take the fleet snapshot with the command and with the tool', { timeout: 120000 }, function () {
  const world = this.newestFleet;
  const timed = (args, input) => {
    const started = Date.now();
    const output = ok(world.local, args, input);
    return { output, milliseconds: Date.now() - started };
  };
  const text = timed(['fleet']);
  const jsonl = timed(['fleet', '--jsonl']);
  const call = { jsonrpc: '2.0', id: 1, method: 'tools/call', params: { name: 'relajo_fleet', arguments: {} } };
  const tool = timed(['mcp'], `${JSON.stringify(call)}\n`);
  const reply = JSON.parse(tool.output.trim());
  assert.ok(reply.result && !reply.result.isError, tool.output);
  world.durations = [text.milliseconds, jsonl.milliseconds, tool.milliseconds];
  world.text = text.output;
  world.tool = reply.result.content[0].text;
  world.records = jsonl.output.trim().split('\n').map((line) => JSON.parse(line));
});

Then('each snapshot finishes rapidly', function () {
  for (const milliseconds of this.newestFleet.durations) {
    assert.ok(milliseconds < rapidMilliseconds, `snapshot took ${milliseconds}ms`);
  }
});

Then('no snapshot shows a stale historical session', function () {
  const world = this.newestFleet;
  for (const output of [world.text, world.tool, JSON.stringify(world.records)]) {
    assert.ok(!output.includes('stale-'), output.slice(0, 2000));
  }
});

function treeIds(text) {
  return text.split('\n').map((line) => line.match(/^\s+(?:session|job) (\S+) /)).filter(Boolean).map((match) => match[1]);
}

function lineOf(text, id) {
  const line = text.split('\n').find((candidate) => new RegExp(`^\\s+(session|job) ${id} `).test(candidate));
  assert.ok(line, `no tree line for ${id} in:\n${text}`);
  return line;
}

function indent(text, id) {
  return lineOf(text, id).search(/\S/);
}

Then('every snapshot shows the active and recent work newest first', function () {
  const world = this.newestFleet;
  const roots = ['newer-orchestrator', 'ended-recently', 'older-orchestrator'];
  const children = ['job-new-running', 'newer-child', 'job-middle-finished', 'older-child', 'job-old-queued'];
  for (const text of [world.text, world.tool]) {
    assert.deepStrictEqual(treeIds(text), [...roots, ...children], text);
    for (const id of children) assert.ok(indent(text, id) > indent(text, 'older-orchestrator'), text);
  }
  const nodes = world.records.filter((entry) => entry.type === 'session' || entry.type === 'job');
  const ages = nodes.map((entry) => entry.age_seconds);
  assert.deepStrictEqual(ages, [...ages].sort((a, b) => a - b), JSON.stringify(nodes));
  assert.deepStrictEqual(nodes.map((entry) => entry.id).sort(), [...roots, ...children].sort());
});

Then('every snapshot reports hosts, capabilities, tiers, meters and nesting in the same formats', function () {
  const world = this.newestFleet;
  for (const text of [world.text, world.tool]) {
    const lines = text.split('\n');
    for (const expected of [
      'hosts:',
      '    capability claude used=1 max=2',
      '  downbox remote unreachable error=',
      '  farbox remote reachable',
      '    capability ollama used=0 max=3',
      'tiers:',
      '  cheap harness=claude model=stub-claude-model effort=medium capability=claude',
      '    meter account=claude window="five_hour" remaining=0.70 reset=',
      'tree:',
    ]) {
      assert.ok(lines.some((line) => line.startsWith(expected)), `no line ${expected} in:\n${text}`);
    }
    assert.ok(lines.some((line) => line.includes('downbox') && line.includes('connection refused')), text);
    assert.ok(indent(text, 'middle') > indent(text, 'top'), text);
    assert.ok(indent(text, 'remote-child') > indent(text, 'top'), text);
    assert.ok(indent(text, 'job-nested') > indent(text, 'middle'), text);
    assert.match(lineOf(text, 'job-nested'), /^\s+job job-nested role=worker host=\S+ tier=cheap model=stub-claude-model capability=claude status=running age=\S+$/);
    assert.match(lineOf(text, 'remote-child'), /host=farbox /);
  }
  const find = (type, key, value) => {
    const found = world.records.find((entry) => entry.type === type && entry[key] === value);
    assert.ok(found, `no ${type} ${value} in ${JSON.stringify(world.records)}`);
    return found;
  };
  assert.strictEqual(find('host', 'name', 'farbox').reachable, true);
  assert.strictEqual(find('host', 'name', 'downbox').reachable, false);
  assert.deepStrictEqual(find('host', 'name', 'farbox').capabilities, [{ name: 'ollama', used: 0, max: 3 }]);
  assert.strictEqual(find('tier', 'name', 'cheap').meters[0].remaining, 0.7);
  assert.strictEqual(find('session', 'id', 'middle').parent, 'top');
  assert.strictEqual(find('session', 'id', 'remote-child').parent, 'top');
  assert.strictEqual(find('job', 'id', 'job-nested').parent, 'middle');
});
