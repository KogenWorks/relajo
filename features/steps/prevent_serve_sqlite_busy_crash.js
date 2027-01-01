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
  buildDir = fs.mkdtempSync(path.join(os.tmpdir(), 'rel-sqlite-busy-bin-'));
  relBinary = path.join(buildDir, 'rel');
  const built = spawnSync('go', ['build', '-o', relBinary, './cmd/rel'], { encoding: 'utf8' });
  assert.strictEqual(built.status, 0, built.stderr);
});

AfterAll(function () {
  fs.rmSync(buildDir, { recursive: true, force: true });
});

After({ timeout: 60000 }, async function () {
  const ctx = this.sqliteBusyServe;
  if (!ctx) return;
  if (ctx.lockDb) {
    try {
      ctx.lockDb.exec('ROLLBACK');
    } catch (_) {}
    try {
      ctx.lockDb.close();
    } catch (_) {}
  }
  await stopDaemon(ctx, 'SIGTERM');
  fs.rmSync(ctx.root, { recursive: true, force: true, maxRetries: 20, retryDelay: 100 });
});

const pause = (ms) => new Promise((resolve) => setTimeout(resolve, ms));

function run(ctx, args) {
  return spawnSync(relBinary, args, {
    cwd: ctx.root,
    env: ctx.env,
    encoding: 'utf8',
    input: '',
    timeout: 60000,
  });
}

function rel(ctx, args) {
  const res = run(ctx, args);
  assert.strictEqual(res.status, 0, `rel ${args.join(' ')}: ${res.error ?? ''}${res.stdout}${res.stderr}`);
  return res.stdout;
}

async function stopDaemon(ctx, signal) {
  const { daemon } = ctx;
  if (!daemon || daemon.exitCode !== null || daemon.signalCode !== null) return;
  const closed = new Promise((resolve) => daemon.on('close', resolve));
  daemon.kill(signal);
  await closed;
}

async function eventually(check, timeoutMs, describe) {
  const deadline = Date.now() + timeoutMs;
  while (!check()) {
    assert.ok(Date.now() < deadline, `timed out: ${describe()}`);
    await pause(25);
  }
}

Given('a running rel serve daemon with capacity for {int} concurrent worker(s)', function (capacity) {
  const root = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), 'rel-sqlite-busy-')));
  const home = path.join(root, 'home');
  fs.mkdirSync(path.join(home, '.config', 'relajo'), { recursive: true });
  const db = path.join(root, 'relajo.db');
  fs.writeFileSync(path.join(home, '.config', 'relajo', 'config.toml'), `db = "${db}"\n`);

  const ctx = {
    root,
    home,
    db,
    env: { HOME: home, PATH: '/usr/bin:/bin' },
    gate: path.join(root, 'release-gate'),
    jobs: [],
    stderr: '',
    daemon: null,
    daemonPid: null,
    lockDb: null,
  };
  this.sqliteBusyServe = ctx;

  rel(ctx, ['capability', 'add', 'worker', '--max', String(capacity)]);

  const daemon = spawn(relBinary, ['serve', '--poll', '25ms'], {
    cwd: root,
    env: ctx.env,
    stdio: ['ignore', 'ignore', 'pipe'],
  });
  daemon.stderr.on('data', (chunk) => {
    ctx.stderr += chunk.toString('utf8');
  });
  ctx.daemon = daemon;
  ctx.daemonPid = daemon.pid;
});

Given('{int} queued jobs with distinct exit codes waiting on a shared release gate', function (count) {
  const ctx = this.sqliteBusyServe;
  const exitCodes = [0, 0, 2, 0, 5, 7, 11, 13];
  for (let i = 0; i < count; i += 1) {
    const exitCode = exitCodes[i % exitCodes.length];
    const output = `job-output-${i}`;
    const ready = path.join(ctx.root, `ready-${i}`);
    const script = `touch "${ready}"; while [ ! -f "${ctx.gate}" ]; do sleep 0.01; done; printf '%s\\n' "${output}"; exit ${exitCode}`;
    const id = rel(ctx, ['job', 'add', '--capability', 'worker', '--cwd', ctx.root, '--', '/bin/sh', '-c', script]).trim();
    ctx.jobs.push({
      id,
      ready,
      exitCode,
      output,
      status: exitCode === 0 ? 'finished' : 'failed',
    });
  }
});

When('all {int} jobs are started and released simultaneously', { timeout: 60000 }, async function (count) {
  const ctx = this.sqliteBusyServe;
  assert.strictEqual(ctx.jobs.length, count, `expected ${count} jobs, got ${ctx.jobs.length}`);

  await eventually(
    () => ctx.jobs.every((job) => fs.existsSync(job.ready)),
    20000,
    () => `jobs did not all reach ready state; stderr=${ctx.stderr}`,
  );

  fs.writeFileSync(ctx.gate, 'go');

  const reader = new DatabaseSync(ctx.db, { readOnly: true });
  try {
    await eventually(
      () => {
        if (ctx.daemon.exitCode !== null) return true;
        return ctx.jobs.every((job) => {
          const row = reader.prepare('SELECT status FROM jobs WHERE id = ?').get(job.id);
          return row && (row.status === 'finished' || row.status === 'failed');
        });
      },
      20000,
      () => `jobs did not all reach terminal state; stderr=${ctx.stderr}`,
    );
  } finally {
    reader.close();
  }
});

Then('every job persists its expected status, exit code, and output', function () {
  const ctx = this.sqliteBusyServe;
  const reader = new DatabaseSync(ctx.db, { readOnly: true });
  try {
    for (const job of ctx.jobs) {
      const row = reader.prepare('SELECT status, exit_code, result FROM jobs WHERE id = ?').get(job.id);
      assert.ok(row, `job ${job.id} missing from store`);
      assert.strictEqual(row.status, job.status, `job ${job.id} status: got ${row.status}, want ${job.status}`);
      assert.strictEqual(row.exit_code, job.exitCode, `job ${job.id} exit_code: got ${row.exit_code}, want ${job.exitCode}`);
      assert.ok(String(row.result).includes(job.output), `job ${job.id} result: got ${JSON.stringify(row.result)}, want substring ${JSON.stringify(job.output)}`);
    }
  } finally {
    reader.close();
  }
});

Then('the rel serve stderr contains no SQLITE_BUSY or database is locked errors', function () {
  const ctx = this.sqliteBusyServe;
  assert.ok(!ctx.stderr.includes('SQLITE_BUSY'), `unexpected SQLITE_BUSY in stderr: ${ctx.stderr}`);
  assert.ok(!ctx.stderr.includes('database is locked'), `unexpected database is locked in stderr: ${ctx.stderr}`);
});

Then('the original rel serve process remains running with zero restarts', function () {
  const ctx = this.sqliteBusyServe;
  assert.strictEqual(ctx.daemon.exitCode, null, `rel serve exited with code ${ctx.daemon.exitCode}; stderr=${ctx.stderr}`);
  assert.strictEqual(ctx.daemon.signalCode, null, `rel serve killed by signal ${ctx.daemon.signalCode}; stderr=${ctx.stderr}`);
  assert.strictEqual(ctx.daemon.pid, ctx.daemonPid, `rel serve pid changed: got ${ctx.daemon.pid}, want ${ctx.daemonPid}`);
});

Then('the rel serve stderr reports zero reaped jobs', function () {
  const ctx = this.sqliteBusyServe;
  assert.ok(!ctx.stderr.includes('reaped'), `unexpected reaped job message in stderr: ${ctx.stderr}`);
});

When('an external process holds a SQLite write lock past busy_timeout while a job is queued', { timeout: 30000 }, async function () {
  const ctx = this.sqliteBusyServe;
  const lockDb = new DatabaseSync(ctx.db);
  ctx.lockDb = lockDb;
  lockDb.exec('BEGIN IMMEDIATE');
  lockDb.exec("INSERT INTO hosts (name, updated_at) VALUES ('external-lock-test', 1)");

  const jobId = `job-after-lock-${Date.now()}`;
  const now = Math.floor(Date.now() / 1000);
  const stmt = lockDb.prepare(`
    INSERT INTO jobs (id, namespace, capability, command_json, cwd, status, created_at, updated_at)
    VALUES (?, 'default', 'worker', ?, ?, 'queued', ?, ?)
  `);
  stmt.run(
    jobId,
    JSON.stringify(['/bin/sh', '-c', "printf 'after-lock-ok\\n'; exit 0"]),
    ctx.root,
    now,
    now,
  );
  ctx.lockJob = {
    id: jobId,
    status: 'finished',
    exitCode: 0,
    output: 'after-lock-ok',
  };

  lockDb.exec('COMMIT');
  lockDb.exec('BEGIN IMMEDIATE');
  lockDb.exec("UPDATE hosts SET updated_at = 2 WHERE name = 'external-lock-test'");

  await pause(6000);
});

Then('once the lock is released the queued job finishes with its expected exit code and output', { timeout: 30000 }, async function () {
  const ctx = this.sqliteBusyServe;
  assert.ok(ctx.lockDb, 'expected held lock database');
  ctx.lockDb.exec('COMMIT');
  ctx.lockDb.close();
  ctx.lockDb = null;

  const reader = new DatabaseSync(ctx.db, { readOnly: true });
  try {
    await eventually(
      () => {
        if (ctx.daemon.exitCode !== null) return true;
        const row = reader.prepare('SELECT status FROM jobs WHERE id = ?').get(ctx.lockJob.id);
        return row && (row.status === 'finished' || row.status === 'failed');
      },
      15000,
      () => `queued job did not finish after lock release; stderr=${ctx.stderr}`,
    );
    const row = reader.prepare('SELECT status, exit_code, result FROM jobs WHERE id = ?').get(ctx.lockJob.id);
    assert.ok(row, `job ${ctx.lockJob.id} missing from store`);
    assert.strictEqual(row.status, ctx.lockJob.status, `status: got ${row.status}, want ${ctx.lockJob.status}`);
    assert.strictEqual(row.exit_code, ctx.lockJob.exitCode, `exit_code: got ${row.exit_code}, want ${ctx.lockJob.exitCode}`);
    assert.ok(String(row.result).includes(ctx.lockJob.output), `result: got ${JSON.stringify(row.result)}, want substring ${JSON.stringify(ctx.lockJob.output)}`);
  } finally {
    reader.close();
  }
  assert.strictEqual(ctx.daemon.exitCode, null, `rel serve exited after lock release with code ${ctx.daemon.exitCode}; stderr=${ctx.stderr}`);
});
