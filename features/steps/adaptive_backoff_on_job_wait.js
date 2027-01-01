const { Given, When, Then, After, BeforeAll, AfterAll } = require('@cucumber/cucumber');
const assert = require('assert');
const fs = require('fs');
const os = require('os');
const path = require('path');
const readline = require('readline');
const { spawn, spawnSync } = require('child_process');
const { DatabaseSync } = require('node:sqlite');

let buildDir;
let relBinary;

BeforeAll({ timeout: 600000 }, function () {
  buildDir = fs.mkdtempSync(path.join(os.tmpdir(), 'rel-backoff-bin-'));
  relBinary = path.join(buildDir, 'rel');
  const built = spawnSync('go', ['build', '-o', relBinary, './cmd/rel'], { encoding: 'utf8' });
  assert.strictEqual(built.status, 0, built.stderr);
});

AfterAll(function () {
  if (buildDir) fs.rmSync(buildDir, { recursive: true, force: true });
});

After(function () {
  const world = this.adaptiveBackoff;
  if (!world) return;
  if (world.server) world.server.kill('SIGKILL');
  fs.rmSync(world.root, { recursive: true, force: true, maxRetries: 10, retryDelay: 200 });
});

function rel(world, args) {
  const res = spawnSync(relBinary, args, { cwd: world.root, env: world.env, encoding: 'utf8', timeout: 30000 });
  assert.strictEqual(res.status, 0, `${res.stdout}${res.stderr}`);
  return res.stdout.trim();
}

function updateJob(world, sql, ...params) {
  const db = new DatabaseSync(world.db);
  db.exec('PRAGMA busy_timeout = 5000');
  db.prepare(sql).run(...params);
  db.close();
}

function addRunningJob(world) {
  const id = rel(world, ['job', 'add', '--capability', 'default', '--cwd', world.root, '--', 'true']);
  const leaseExpiresAt = Math.floor(Date.now() / 1000) + 600;
  updateJob(world, "UPDATE jobs SET status = 'running', lease_expires_at = ? WHERE id = ?", leaseExpiresAt, id);
  return id;
}

function finishJob(world, id) {
  updateJob(world, "UPDATE jobs SET status = 'finished', exit_code = 0 WHERE id = ?", id);
  fs.writeFileSync(`${world.db}.wake`, id);
}

function sleep(ms) {
  return new Promise((resolve) => setTimeout(resolve, ms));
}

Given('a local job wait environment', function () {
  const world = {};
  this.adaptiveBackoff = world;
  world.root = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), 'rel-backoff-')));
  world.db = path.join(world.root, 'relajo.db');
  const configDir = path.join(world.root, '.config', 'relajo');
  fs.mkdirSync(configDir, { recursive: true });
  fs.writeFileSync(path.join(configDir, 'config.toml'), `db = "${world.db}"\n`);
  world.env = { HOME: world.root, PATH: '/usr/bin:/bin' };
  rel(world, ['capability', 'add', 'default', '--max', '2']);
});

When('fast local jobs finish just after a wait on each of them starts', { timeout: 60000 }, async function () {
  const world = this.adaptiveBackoff;
  world.server = spawn(relBinary, ['mcp'], { cwd: world.root, env: world.env, stdio: ['pipe', 'pipe', 'ignore'] });
  const replies = readline.createInterface({ input: world.server.stdout })[Symbol.asyncIterator]();
  world.latencies = [];
  for (let trial = 1; trial <= 15; trial += 1) {
    const id = addRunningJob(world);
    const replied = replies.next().then((line) => ({ at: performance.now(), reply: JSON.parse(line.value) }));
    world.server.stdin.write(`${JSON.stringify({
      jsonrpc: '2.0',
      id: trial,
      method: 'tools/call',
      params: { name: 'relajo_wait', arguments: { ids: [id], timeout: '10s' } },
    })}\n`);
    await sleep(5);
    finishJob(world, id);
    const finishedAt = performance.now();
    const { at, reply } = await replied;
    assert.match(reply.result.content[0].text, /status=finished/);
    world.latencies.push(at - finishedAt);
  }
});

Then('the median time from job completion to the wait result is under {int} milliseconds', function (limit) {
  const sorted = [...this.adaptiveBackoff.latencies].sort((a, b) => a - b);
  const median = sorted[Math.floor(sorted.length / 2)];
  assert.ok(median < limit, `got median ${median.toFixed(1)}ms, want < ${limit}ms; all: ${sorted.map((ms) => ms.toFixed(1)).join(' ')}`);
});

When('a wait on a job that never finishes runs for {int} seconds', { timeout: 30000 }, function (seconds) {
  const world = this.adaptiveBackoff;
  const id = addRunningJob(world);
  const measureChildCPU = [
    'import json, resource, subprocess, sys',
    'done = subprocess.run(sys.argv[1:], capture_output=True, text=True)',
    'used = resource.getrusage(resource.RUSAGE_CHILDREN)',
    'print(json.dumps({"output": done.stdout + done.stderr, "cpuMs": (used.ru_utime + used.ru_stime) * 1000}))',
  ].join('\n');
  const res = spawnSync('python3', ['-I', '-c', measureChildCPU, relBinary, 'job', 'wait', id, '--timeout', `${seconds}s`], {
    cwd: world.root,
    env: world.env,
    encoding: 'utf8',
    timeout: 20000,
  });
  assert.strictEqual(res.status, 0, res.stderr);
  world.idleWait = JSON.parse(res.stdout);
});

Then('the wait times out having used less than {int} milliseconds of CPU time', function (limit) {
  const { output, cpuMs } = this.adaptiveBackoff.idleWait;
  assert.match(output, /timed out after 3s/);
  assert.ok(cpuMs < limit, `got ${cpuMs.toFixed(0)}ms CPU, want < ${limit}ms`);
});
