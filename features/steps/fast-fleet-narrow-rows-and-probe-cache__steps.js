const { Given, When, Then, After } = require('@cucumber/cucumber');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const { spawnSync } = require('node:child_process');
const { DatabaseSync } = require('node:sqlite');

const prefix = 'fast-fleet-narrow-rows-and-probe-cache: ';
const driver = './features/steps/fast-fleet-narrow-rows-and-probe-cache__driver';
const toolPath = '/usr/bin:/bin:/usr/sbin:/sbin';

After(function () {
  for (const root of this.fastFleetRoots ?? []) fs.rmSync(root, { recursive: true, force: true });
});

function run(command, args, options = {}) {
  const result = spawnSync(command, args, { encoding: 'utf8', timeout: 100000, maxBuffer: 16 * 1024 * 1024, ...options });
  assert.equal(result.status, 0, `got ${command} ${args.join(' ')} ${result.error ?? ''}${result.stdout}${result.stderr}, want success`);
  return result.stdout;
}

function fixture(world) {
  const root = fs.mkdtempSync(path.join(os.tmpdir(), 'rel-fast-fleet-'));
  (world.fastFleetRoots ??= []).push(root);
  const made = {
    root,
    home: path.join(root, 'home'),
    db: path.join(root, 'rel.db'),
    rel: path.join(root, 'rel'),
    driver: path.join(root, 'driver'),
    path: toolPath,
  };
  fs.mkdirSync(made.home);
  run('go', ['build', '-o', made.rel, './cmd/rel']);
  return made;
}

function rel(made, args) {
  return run(made.rel, ['--db', made.db, ...args], { cwd: made.root, env: { HOME: made.home, PATH: made.path } });
}

function history(world, sessions, jobs) {
  const made = fixture(world);
  run('go', ['build', '-o', made.driver, driver]);
  rel(made, ['sessions', 'list']);
  const now = Math.floor(Date.now() / 1000);
  const long = 'long text '.repeat(200);
  const db = new DatabaseSync(made.db);
  try {
    db.exec('PRAGMA busy_timeout = 10000');
    const session = db.prepare(`INSERT INTO sessions
      (id, harness, job_id, state, first_prompt, summary, started_at, last_activity_at, created_at, updated_at)
      VALUES (?, 'claude', ?, 'idle', ?, ?, ?, ?, ?, ?)`);
    const add = (id, age, job = '') => session.run(id, job, long, long, now - age, now - age, now - age, now - age);
    const job = db.prepare(`INSERT INTO jobs
      (id, capability, command_json, cwd, status, result, created_at, finished_at, updated_at)
      VALUES (?, 'claude', ?, '/', ?, ?, ?, ?, ?)`);
    const command = JSON.stringify(['echo', long]);
    db.exec('BEGIN');
    for (let index = 0; index < sessions; index++) add(`history-${index}`, 60 * 24 * 60 * 60);
    for (let index = 0; index < jobs; index++) {
      const at = now - 3 * 24 * 60 * 60 - index;
      job.run(`job-done-${index}`, command, 'finished', long, at, at, at);
    }
    job.run('job-linked', command, 'running', '', now - 60, null, now);
    add('job-linked-session', 60, 'job-linked');
    add('active-session', 60);
    db.exec('COMMIT');
  } finally {
    db.close();
  }
  return made;
}

function showsActiveWork(output) {
  for (const want of [/session active-session /, /\n {2}job job-linked [^\n]*status=running[^\n]*\n {4}session job-linked-session /]) {
    assert.match(output, want, `got ${output}, want ${want}`);
  }
}

function drive(made, args) {
  return JSON.parse(run(made.driver, args, { cwd: made.root, env: { HOME: made.home, PATH: made.path } }));
}

Given(prefix + 'a history of {int} old sessions and {int} finished jobs', { timeout: 110000 }, function (sessions, jobs) {
  this.fastFleet = history(this, sessions, jobs);
});

Given(prefix + 'a second history of {int} old sessions and {int} finished jobs', { timeout: 110000 }, function (sessions, jobs) {
  this.fastFleetSecond = history(this, sessions, jobs);
});

When(prefix + 'I time rel fleet', { timeout: 110000 }, function () {
  const made = this.fastFleet;
  this.timing = drive(made, ['time-cli', made.rel, made.db, '15']);
});

When(prefix + 'I time relajo_fleet on one MCP server', { timeout: 110000 }, function () {
  const made = this.fastFleet;
  this.timing = drive(made, ['time-mcp', made.rel, made.db, '5']);
});

Then(prefix + 'the timed output shows the active work', function () {
  showsActiveWork(this.timing.output);
});

Then(prefix + 'the median call takes less than {int} ms', function (budget) {
  assert.ok(this.timing.median_ms < budget, `got median ${this.timing.median_ms} ms, want less than ${budget} ms`);
});

When(prefix + 'I count the store statements of one fleet snapshot of each history', { timeout: 60000 }, function () {
  this.counts = [this.fastFleet, this.fastFleetSecond].map((made) => drive(made, ['count', made.db]));
});

Then(prefix + 'each snapshot shows the active work', function () {
  for (const count of this.counts) showsActiveWork(count.output);
});

Then(prefix + 'each snapshot runs at most {int} statements', function (bound) {
  const got = this.counts.map((count) => count.statements);
  assert.ok(got.every((statements) => statements > 0 && statements <= bound), `got ${got.join(' and ')} statements, want 1 to ${bound}`);
});

function reportPages(made, pages) {
  fs.writeFileSync(path.join(made.bin, 'vmstat.txt'),
    `Mach Virtual Memory Statistics: (page size of 4096 bytes)\nPages free: ${pages}.\nPages inactive: 0.\n`);
}

Given(prefix + 'probe tools that report {int} free pages', { timeout: 110000 }, function (pages) {
  const made = fixture(this);
  made.bin = path.join(made.root, 'bin');
  made.path = `${made.bin}:/usr/bin:/bin`;
  fs.mkdirSync(made.bin);
  fs.writeFileSync(path.join(made.bin, 'delay'), '0');
  reportPages(made, pages);
  const wait = `sleep "$(cat '${made.bin}/delay')"`;
  fs.writeFileSync(path.join(made.bin, 'vm_stat'), `#!/bin/sh\n${wait}\ncat '${made.bin}/vmstat.txt'\n`, { mode: 0o755 });
  fs.writeFileSync(path.join(made.bin, 'sysctl'),
    `#!/bin/sh\n${wait}\ncase "$2" in\nhw.memsize) echo 17179869184 ;;\n*) echo '{ 1.00 1.00 1.00 }' ;;\nesac\n`, { mode: 0o755 });
  rel(made, ['sessions', 'list']);
  this.probe = made;
});

Given(prefix + 'each probe tool takes {int} ms', function (delay) {
  fs.writeFileSync(path.join(this.probe.bin, 'delay'), String(delay / 1000));
});

When(prefix + 'the probe tools report {int} free pages', function (pages) {
  reportPages(this.probe, pages);
});

When(prefix + 'I read the local host from rel fleet', { timeout: 60000 }, function () {
  const started = Date.now();
  const output = rel(this.probe, ['--jsonl', 'fleet', '--local']);
  this.probeMilliseconds = Date.now() - started;
  this.localHost = output.trim().split('\n').map((line) => JSON.parse(line)).find((record) => record.type === 'host');
});

When(prefix + '{int} seconds pass', { timeout: 60000 }, async function (seconds) {
  await new Promise((resolve) => setTimeout(resolve, seconds * 1000));
});

Then(prefix + 'the local host has {int} free memory bytes', function (bytes) {
  assert.equal(this.localHost.free_memory_bytes, bytes, `got ${this.localHost.free_memory_bytes} free bytes, want ${bytes}`);
});

Then(prefix + 'that read takes less than {int} ms', function (budget) {
  assert.ok(this.probeMilliseconds < budget, `got ${this.probeMilliseconds} ms, want less than ${budget} ms`);
});
