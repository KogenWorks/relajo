const { Given, When, Then, After, BeforeAll, AfterAll } = require('@cucumber/cucumber');
const assert = require('assert');
const fs = require('fs');
const os = require('os');
const path = require('path');
const { spawn, spawnSync } = require('child_process');

let buildDir;
let relBinary;

BeforeAll({ timeout: 600000 }, function () {
  buildDir = fs.mkdtempSync(path.join(os.tmpdir(), 'rel-waitdedup-bin-'));
  relBinary = path.join(buildDir, 'rel');
  const built = spawnSync('go', ['build', '-o', relBinary, './cmd/rel'], { encoding: 'utf8' });
  assert.strictEqual(built.status, 0, built.stderr);
});

AfterAll(function () {
  fs.rmSync(buildDir, { recursive: true, force: true });
});

After({ timeout: 60000 }, async function () {
  for (const machine of this.waitDedup || []) {
    await stopService(machine);
    fs.rmSync(machine.root, { recursive: true, force: true, maxRetries: 10, retryDelay: 200 });
  }
});

function pause(milliseconds) {
  return new Promise((resolve) => setTimeout(resolve, milliseconds));
}

function createMachine(world, config) {
  const root = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), 'rel-waitdedup-')));
  const home = path.join(root, 'home');
  fs.mkdirSync(path.join(home, '.config', 'relajo'), { recursive: true });
  const machine = { root, home, env: { HOME: home, PATH: '/usr/bin:/bin' } };
  writeConfig(machine, config);
  (world.waitDedup ||= []).push(machine);
  return machine;
}

function writeConfig(machine, config) {
  fs.writeFileSync(path.join(machine.home, '.config', 'relajo', 'config.toml'), `db = "${path.join(machine.root, 'relajo.db')}"\n${config}`);
}

function ok(machine, args) {
  const result = spawnSync(relBinary, args, { cwd: machine.root, env: machine.env, encoding: 'utf8', input: '', timeout: 30000 });
  assert.strictEqual(result.status, 0, `rel ${args.join(' ')}: ${result.stdout}${result.stderr}`);
  return result.stdout;
}

function startService(machine) {
  machine.service = spawn(relBinary, ['serve', '--poll', '20ms'], { cwd: machine.root, env: machine.env, stdio: 'ignore' });
}

async function stopService(machine) {
  const { service } = machine;
  if (!service || service.exitCode !== null) return;
  const closed = new Promise((resolve) => service.on('close', resolve));
  service.kill('SIGTERM');
  await closed;
}

function jobLine(machine) {
  return ok(machine, ['job', 'list']).split('\n').find((line) => line.startsWith(`${machine.job}:`)) || '';
}

function eventCount(machine, kind) {
  const summary = ok(machine, ['stats', '--jsonl']).trim().split('\n').map((line) => JSON.parse(line)).find((entry) => entry.type === 'summary');
  assert.ok(summary, 'stats printed no summary');
  return summary.events_by_kind[kind] || 0;
}

async function until(machine, pattern, milliseconds) {
  const deadline = Date.now() + milliseconds;
  while (!pattern.test(jobLine(machine))) {
    assert.ok(Date.now() < deadline, `timed out waiting for ${pattern}, got ${jobLine(machine)}`);
    await pause(100);
  }
}

function queueJob(machine, capability, extra) {
  ok(machine, ['capability', 'add', capability, '--max', '1']);
  machine.job = ok(machine, ['job', 'add', '--capability', capability, ...extra, '--', 'true']).trim();
}

const quotaTier = '[tiers.metered]\nharness = "codex"\nmodel = "stub-codex-model"\neffort = "medium"\n';

function seedExhaustedQuota(machine, firstReset, secondReset) {
  const sessions = path.join(machine.home, '.codex', 'sessions');
  fs.mkdirSync(sessions, { recursive: true });
  const window = (minutes, resetsAt) => ({ used_percent: 100, window_minutes: minutes, resets_at: resetsAt });
  fs.writeFileSync(path.join(sessions, 'rollout.jsonl'), `${JSON.stringify({
    timestamp: new Date().toISOString(),
    rate_limits: { primary: window(300, firstReset), secondary: window(10080, secondReset) },
  })}\n`);
}

Given('a queued job blocked by a quota floor and another blocked by a host headroom floor', function () {
  const quota = createMachine(this, quotaTier);
  const reset = Math.floor(Date.now() / 1000) + 3600;
  seedExhaustedQuota(quota, reset, reset);
  queueJob(quota, 'worker', ['--tier', 'metered']);
  const headroom = createMachine(this, 'min_free_memory_bytes = 1000000000000000\n');
  queueJob(headroom, 'ollama', []);
});

When('the daemon runs for more than thirty ticks', { timeout: 60000 }, async function () {
  for (const machine of this.waitDedup) startService(machine);
  for (const machine of this.waitDedup) await until(machine, /status=queued .*reason="[^"]+"/, 20000);
  await pause(3000);
});

Then('each blocked job has recorded at most one wait event', function () {
  const [quota, headroom] = this.waitDedup;
  assert.match(jobLine(quota), /status=queued .*reason=".*min_remaining.*"/);
  assert.match(jobLine(headroom), /status=queued .*reason="free memory .*below floor.*"/);
  assert.strictEqual(eventCount(quota, 'meter_wait'), 1);
  assert.strictEqual(eventCount(headroom, 'headroom_refusal'), 1);
});

Given('a queued job blocked by two quota windows that reset one after the other', function () {
  const quota = createMachine(this, quotaTier);
  const now = Math.floor(Date.now() / 1000);
  quota.firstReset = now + 8;
  quota.secondReset = now + 14;
  seedExhaustedQuota(quota, quota.firstReset, quota.secondReset);
  queueJob(quota, 'worker', ['--tier', 'metered']);
});

When('the daemon runs until the first window has reset', { timeout: 60000 }, async function () {
  const [quota] = this.waitDedup;
  const resetText = (seconds) => new Date(seconds * 1000).toISOString().replace('.000Z', 'Z');
  startService(quota);
  await until(quota, new RegExp(resetText(quota.firstReset)), 7000);
  assert.strictEqual(eventCount(quota, 'meter_wait'), 1);
  await until(quota, new RegExp(resetText(quota.secondReset)), 12000);
});

Then('a second wait event is recorded for the new wait reason', function () {
  assert.strictEqual(eventCount(this.waitDedup[0], 'meter_wait'), 2);
});

Then('the job dispatches promptly once the second window has reset', { timeout: 60000 }, async function () {
  const [quota] = this.waitDedup;
  await until(quota, /status=finished/, quota.secondReset * 1000 - Date.now() + 5000);
  assert.strictEqual(eventCount(quota, 'meter_wait'), 2);
});
