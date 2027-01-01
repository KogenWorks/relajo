const { Given, When, Then, After } = require('@cucumber/cucumber');
const assert = require('node:assert/strict');
const { spawnSync } = require('node:child_process');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const { DatabaseSync } = require('node:sqlite');

const P = 'job-list-status-filter-flag:';
const words = (text) => text.split(' ').filter(Boolean);

function rel(world, args) {
  return spawnSync(world.bin, ['--db', world.db, ...args], { cwd: world.root, env: world.env, encoding: 'utf8', timeout: 60000 });
}

function succeed(world, args) {
  const result = rel(world, args);
  assert.equal(result.status, 0, `rel ${args.join(' ')}: ${result.error ?? ''}${result.stdout}${result.stderr}`);
  return result.stdout;
}

function newStore(scenario, config) {
  const root = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), 'rel-status-')));
  scenario.statusRoots = [...(scenario.statusRoots ?? []), root];
  const world = {
    root,
    bin: path.join(root, 'rel'),
    db: path.join(root, 'relajo.db'),
    env: { HOME: root, PATH: `${root}:/usr/bin:/bin` },
  };
  const configDir = path.join(root, '.config', 'relajo');
  fs.mkdirSync(configDir, { recursive: true });
  fs.writeFileSync(path.join(configDir, 'config.toml'), config);
  const built = spawnSync('go', ['build', '-o', world.bin, './cmd/rel'], { encoding: 'utf8', timeout: 100000 });
  assert.equal(built.status, 0, `${built.error ?? ''}${built.stderr}`);
  succeed(world, ['capability', 'add', 'claude', '--max', '4']);
  scenario.statusWorld = world;
  return world;
}

function seed(world, jobs) {
  const database = new DatabaseSync(world.db);
  try {
    database.exec('PRAGMA busy_timeout = 10000');
    database.exec('BEGIN');
    const insert = database.prepare(`INSERT INTO jobs (id, capability, command_json, cwd, status, host, created_at, updated_at)
      VALUES (?, 'claude', '["true"]', '/w', ?, ?, ?, ?)`);
    const start = Math.floor(Date.now() / 1000) - jobs.length;
    jobs.forEach(({ id, status, host = '' }, index) => insert.run(id, status, host, start + index, start + index));
    database.exec('COMMIT');
  } finally {
    database.close();
  }
}

function numbered(status, count, host) {
  return Array.from({ length: count }, (_, i) => ({ id: `job-${status}-${i + 1}`, status, host }));
}

function listed(world) {
  const { status, stdout, stderr } = world.result;
  assert.equal(status, 0, `got exit ${status}, want 0: ${stdout}${stderr}`);
  return [...stdout.matchAll(/^(job-[^:]+):\d+:\d+: note: /gm)].map((match) => match[1]);
}

After(function () {
  for (const root of this.statusRoots ?? []) fs.rmSync(root, { recursive: true, force: true });
});

Given(`${P} a job store with {int} jobs in each status`, { timeout: 115000 }, function (count) {
  const world = newStore(this, '');
  seed(world, ['queued', 'running', 'finished', 'failed', 'unreachable']
    .flatMap((status) => numbered(status, count, status === 'unreachable' ? 'gone' : '')));
});

Given(`${P} a job store with {int} failed jobs older than {int} queued jobs`, { timeout: 115000 }, function (failed, queued) {
  const world = newStore(this, '');
  seed(world, [...numbered('failed', failed), ...numbered('queued', queued)]);
});

Given(`${P} {int} jobs stored as running on a remote host that reports them finished`, { timeout: 115000 }, function (count) {
  const world = newStore(this, '[hosts.worker]\nssh = "bot@worker.local"\ncapabilities = ["browser"]\n');
  world.remoteIds = Array.from({ length: count }, (_, i) => `job-remote-${i + 1}`);
  seed(world, world.remoteIds.map((id) => ({ id, status: 'running', host: 'worker' })));
  const reply = path.join(world.root, 'reply.jsonl');
  fs.writeFileSync(reply, world.remoteIds.map((id) => `${JSON.stringify({
    path: id, line: 0, column: 0, level: 'note', message: 'status=finished capability=claude exit_code=0',
  })}\n`).join(''));
  world.calls = path.join(world.root, 'ssh.log');
  fs.writeFileSync(world.calls, '');
  fs.writeFileSync(path.join(world.root, 'ssh'), `#!/bin/sh\necho call >> '${world.calls}'\nexec cat '${reply}'\n`, { mode: 0o755 });
});

When(`${P} I list jobs with {string}`, { timeout: 70000 }, function (flags) {
  this.statusWorld.result = rel(this.statusWorld, ['job', 'list', ...words(flags)]);
});

Then(`${P} the listed jobs are exactly {string}`, function (ids) {
  const got = listed(this.statusWorld);
  assert.deepEqual(got, words(ids), `got jobs ${got.join(' ')}, want ${ids}`);
});

Then(`${P} the JSON jobs are exactly {string}`, function (ids) {
  const { status, stdout, stderr } = this.statusWorld.result;
  assert.equal(status, 0, `got exit ${status}, want 0: ${stdout}${stderr}`);
  const got = JSON.parse(stdout).map((job) => job.id);
  assert.deepEqual(got, words(ids), `got jobs ${got.join(' ')}, want ${ids}`);
});

Then(`${P} the output says {string}`, function (text) {
  const { stdout } = this.statusWorld.result;
  assert.ok(stdout.includes(text), `got ${stdout}, want ${text}`);
});

Then(`${P} the command fails naming {string} and the statuses {string}`, function (value, statuses) {
  const { status, stdout, stderr } = this.statusWorld.result;
  const output = `${stdout}${stderr}`;
  assert.ok(status > 0, `got exit ${status}, want non-zero: ${output}`);
  for (const word of [value, ...words(statuses)]) {
    assert.ok(output.includes(word), `got ${output}, want it to name ${word}`);
  }
});

Then(`${P} all {int} remote jobs are listed`, function (count) {
  const got = listed(this.statusWorld).sort();
  assert.equal(got.length, count, `got ${got.length} jobs, want ${count}`);
  assert.deepEqual(got, [...this.statusWorld.remoteIds].sort());
});

Then(`${P} the remote host was called at most {int} time(s)`, function (limit) {
  const calls = fs.readFileSync(this.statusWorld.calls, 'utf8').split('\n').filter(Boolean).length;
  assert.ok(calls <= limit, `got ${calls} ssh calls, want at most ${limit}`);
});
