const { Given, When, Then, After, BeforeAll, AfterAll } = require('@cucumber/cucumber');
const assert = require('assert');
const fs = require('fs');
const os = require('os');
const path = require('path');
const { spawn, spawnSync } = require('child_process');
const { DatabaseSync } = require('node:sqlite');

let buildDir;
let relBinary;

BeforeAll({ timeout: 600000 }, function () {
  buildDir = fs.mkdtempSync(path.join(os.tmpdir(), 'rel-idlecpu-bin-'));
  relBinary = path.join(buildDir, 'rel');
  const built = spawnSync('go', ['build', '-o', relBinary, './cmd/rel'], { encoding: 'utf8' });
  assert.strictEqual(built.status, 0, built.stderr);
});

AfterAll(function () {
  fs.rmSync(buildDir, { recursive: true, force: true });
});

After({ timeout: 30000 }, async function () {
  const world = this.idleCpu;
  if (!world) return;
  fs.writeFileSync(path.join(world.root, 'release'), '');
  for (const id of world.jobs) rel(world, ['job', 'stop', id]);
  if (world.daemon && world.daemon.exitCode === null && world.daemon.signalCode === null) {
    const closed = new Promise((resolve) => world.daemon.on('close', resolve));
    world.daemon.kill('SIGTERM');
    await closed;
  }
  fs.rmSync(world.root, { recursive: true, force: true, maxRetries: 10, retryDelay: 200 });
});

function rel(world, args) {
  return spawnSync(relBinary, args, { cwd: world.work, env: world.env, encoding: 'utf8', input: '', timeout: 30000 });
}

function ok(world, args) {
  const result = rel(world, args);
  assert.strictEqual(result.status, 0, `${result.stdout}${result.stderr}`);
  return result.stdout.trim();
}

function sleep(milliseconds) {
  return new Promise((resolve) => setTimeout(resolve, milliseconds));
}

async function until(what, limit, check) {
  const deadline = Date.now() + limit;
  while (!check()) {
    assert.ok(Date.now() < deadline, `timed out waiting for ${what}`);
    await sleep(200);
  }
}

function withDatabase(world, work) {
  const database = new DatabaseSync(world.db);
  try {
    database.exec('PRAGMA busy_timeout = 10000');
    return work(database);
  } finally {
    database.close();
  }
}

function addSession(database, session) {
  database.prepare(`INSERT INTO sessions
    (id, harness, transcript, parent_session_id, state, last_entry_at, last_activity_at, created_at, updated_at)
    VALUES (?, 'claude', ?, ?, ?, ?, ?, ?, ?)`)
    .run(session.id, session.transcript ?? '', session.parent ?? '', session.state ?? '',
      session.at, session.at, session.at, session.at);
}

function seconds() {
  return Math.floor(Date.now() / 1000);
}

function assistantEntry(at) {
  return JSON.stringify({ type: 'assistant', timestamp: new Date(at).toISOString() });
}

function resumes(world) {
  const log = path.join(world.root, 'claude.log');
  return fs.existsSync(log) ? fs.readFileSync(log, 'utf8').split('\n') : [];
}

function processorSeconds(pid) {
  const result = spawnSync('ps', ['-o', 'time=', '-p', String(pid)], { encoding: 'utf8' });
  assert.strictEqual(result.status, 0, result.stderr);
  const [days, clock] = result.stdout.trim().includes('-') ? result.stdout.trim().split('-') : ['0', result.stdout.trim()];
  return Number(days) * 86400 + clock.split(':').reduce((total, part) => total * 60 + Number(part), 0);
}

function startDaemon(world) {
  world.daemonOutput = '';
  world.daemon = spawn(relBinary, ['serve'], { cwd: world.work, env: world.env, stdio: ['ignore', 'pipe', 'pipe'] });
  world.daemon.stdout.on('data', (data) => { world.daemonOutput += data; });
  world.daemon.stderr.on('data', (data) => { world.daemonOutput += data; });
}

Given('a catalog with {int} historical sessions and no running jobs', { timeout: 60000 }, function (count) {
  const world = { jobs: [] };
  this.idleCpu = world;
  world.root = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), 'rel-idlecpu-')));
  for (const name of ['home', 'work', 'bin']) {
    world[name] = path.join(world.root, name);
    fs.mkdirSync(world[name]);
  }
  world.db = path.join(world.root, 'relajo.db');
  fs.writeFileSync(path.join(world.bin, 'claude'), `#!/bin/sh\nprintf '%s ' "$@" | tr '\\n' ' ' >> "${world.root}/claude.log"\necho >> "${world.root}/claude.log"\n`, { mode: 0o755 });
  const directory = path.join(world.home, '.config', 'relajo');
  fs.mkdirSync(directory, { recursive: true });
  fs.writeFileSync(path.join(directory, 'config.toml'), `db = "${world.db}"\n[tiers.cheap]\nharness = "claude"\nmodel = "stub-model"\n`);
  world.env = { HOME: world.home, PATH: `${world.bin}:/usr/bin:/bin` };
  ok(world, ['capability', 'add', 'shell', '--max', '4']);
  const old = seconds() - 90 * 24 * 3600;
  withDatabase(world, (database) => {
    database.exec('BEGIN');
    for (let index = 0; index < count; index += 1) {
      addSession(database, { id: `historical-${index}`, parent: index % 2 ? `historical-${index - 1}` : '', at: old });
    }
    database.exec('COMMIT');
  });
});

Given('the daemon is running', { timeout: 30000 }, async function () {
  const world = this.idleCpu;
  startDaemon(world);
  await until('the daemon to start', 20000, () => world.daemonOutput.includes('started'));
});

When('the daemon runs idle over many ticks', { timeout: 60000 }, async function () {
  const world = this.idleCpu;
  startDaemon(world);
  await until('the daemon to start', 20000, () => world.daemonOutput.includes('started'));
  await sleep(3000);
  const before = processorSeconds(world.daemon.pid);
  await sleep(8000);
  world.used = processorSeconds(world.daemon.pid) - before;
  assert.strictEqual(world.daemon.exitCode, null, world.daemonOutput);
});

Then('the daemon uses little processor time', function () {
  assert.ok(this.idleCpu.used < 1.6, `idle daemon used ${this.idleCpu.used}s of processor time in 8s`);
});

When('a parent session queues a new job', function () {
  const world = this.idleCpu;
  withDatabase(world, (database) => addSession(database, { id: 'waking-parent', at: seconds() }));
  const output = ok(world, ['job', 'add', '--capability', 'shell', '--parent', 'waking-parent', '--', 'sh', '-c', 'echo wake-proof']);
  world.quick = output.split('\n')[0];
  world.jobs.push(world.quick);
});

Then('the job is dispatched promptly and the parent is woken', { timeout: 30000 }, async function () {
  const world = this.idleCpu;
  await until('the job to finish and wake its parent', 10000, () => resumes(world)
    .some((line) => line.includes('waking-parent') && line.includes('wake-proof')));
});

When('a session with an unfinished job becomes idle long enough', function () {
  const world = this.idleCpu;
  const lastEntry = Date.now() - 55 * 60 * 1000 + 8000;
  const transcript = path.join(world.root, 'waiting.jsonl');
  fs.writeFileSync(transcript, `${assistantEntry(lastEntry)}\n`);
  withDatabase(world, (database) => addSession(database, { id: 'waiting-parent', transcript, at: Math.floor(lastEntry / 1000) }));
  const output = ok(world, ['job', 'add', '--capability', 'shell', '--parent', 'waiting-parent', '--', 'sh', '-c',
    `while [ ! -f "${world.root}/release" ] && [ -d "${world.root}" ]; do sleep 0.1; done`]);
  world.jobs.push(output.split('\n')[0]);
});

Then('that session receives an idle ping', { timeout: 120000 }, async function () {
  const world = this.idleCpu;
  await until('an idle ping', 90000, () => resumes(world)
    .some((line) => line.includes('waiting-parent') && line.includes('Ping:')));
});

When('a child worker of that session gets stuck', function () {
  const world = this.idleCpu;
  const timestamp = new Date().toISOString();
  const lines = [1, 2, 3].flatMap((id) => [
    JSON.stringify({ type: 'assistant', timestamp, message: { content: [{ type: 'tool_use', id: `${id}`, name: 'Bash', input: { command: 'fail' } }] } }),
    JSON.stringify({ type: 'user', timestamp, message: { content: [{ type: 'tool_result', tool_use_id: `${id}`, is_error: true, content: 'boom' }] } }),
  ]);
  const transcript = path.join(world.root, 'stuck.jsonl');
  fs.writeFileSync(transcript, `${lines.join('\n')}\n`);
  withDatabase(world, (database) => addSession(database, { id: 'stuck-child', parent: 'waiting-parent', transcript, at: seconds() }));
});

function stuckNotifications(world) {
  return withDatabase(world, (database) => database
    .prepare("SELECT body FROM messages WHERE session_id = 'waiting-parent' AND kind = 'stuck'").all());
}

Then('the parent session receives one stuck notification', { timeout: 120000 }, async function () {
  const world = this.idleCpu;
  await until('a stuck notification', 90000, () => stuckNotifications(world).length > 0);
  const notifications = stuckNotifications(world);
  assert.strictEqual(notifications.length, 1);
  assert.ok(notifications[0].body.includes('stuck-child'), notifications[0].body);
});
