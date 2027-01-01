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
  buildDir = fs.mkdtempSync(path.join(os.tmpdir(), 'rel-decoupled-bin-'));
  relBinary = path.join(buildDir, 'rel');
  const built = spawnSync('go', ['build', '-o', relBinary, './cmd/rel'], { encoding: 'utf8' });
  assert.strictEqual(built.status, 0, built.stderr);
});

AfterAll(function () {
  fs.rmSync(buildDir, { recursive: true, force: true });
});

After({ timeout: 60000 }, async function () {
  const machine = this.decoupledPolling;
  if (!machine) return;
  await stopDaemon(machine, 'SIGTERM');
  for (const id of machine.jobs) run(machine, ['job', 'stop', id]);
  for (const pid of recordedPids(machine)) {
    if (alive(pid)) process.kill(pid, 'SIGKILL');
  }
  fs.rmSync(machine.root, { recursive: true, force: true, maxRetries: 20, retryDelay: 100 });
});

const pause = (milliseconds) => new Promise((resolve) => setTimeout(resolve, milliseconds));
const seconds = () => Math.floor(Date.now() / 1000);

function createMachine(world, config) {
  const root = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), 'rel-decoupled-')));
  const home = path.join(root, 'home');
  const bin = path.join(root, 'bin');
  fs.mkdirSync(path.join(home, '.config', 'relajo'), { recursive: true });
  fs.mkdirSync(bin);
  const machine = { root, home, bin, db: path.join(root, 'relajo.db'), jobs: [], env: { HOME: home, PATH: `${bin}:/usr/bin:/bin` } };
  fs.writeFileSync(path.join(home, '.config', 'relajo', 'config.toml'), `db = "${machine.db}"\n${config(root)}`);
  world.decoupledPolling = machine;
  return machine;
}

function script(machine, name, body) {
  fs.writeFileSync(path.join(machine.bin, name), `#!/bin/sh\n${body}\n`, { mode: 0o755 });
}

function run(machine, args) {
  return spawnSync(relBinary, args, { cwd: machine.root, env: machine.env, encoding: 'utf8', input: '', timeout: 60000 });
}

function rel(machine, args) {
  const result = run(machine, args);
  assert.strictEqual(result.status, 0, `rel ${args.join(' ')}: ${result.error ?? ''}${result.stdout}${result.stderr}`);
  return result.stdout;
}

function startDaemon(machine, extra = []) {
  machine.daemon = spawn(relBinary, ['serve', '--poll', '50ms', ...extra], { cwd: machine.root, env: machine.env, stdio: 'ignore' });
}

async function stopDaemon(machine, signal) {
  const { daemon } = machine;
  if (!daemon || daemon.exitCode !== null || daemon.signalCode !== null) return;
  const closed = new Promise((resolve) => daemon.on('close', resolve));
  daemon.kill(signal);
  await closed;
}

function addJob(machine, args, command) {
  const id = rel(machine, ['job', 'add', ...args, '--cwd', machine.root, '--', ...command]).trim();
  machine.jobs.push(id);
  return id;
}

const jobLine = (machine, id) => rel(machine, ['job', 'list']).split('\n').find((line) => line.startsWith(`${id}:`)) ?? '';

async function eventually(check, milliseconds, describe) {
  const deadline = Date.now() + milliseconds;
  while (!check()) {
    assert.ok(Date.now() < deadline, `timed out: ${describe()}`);
    await pause(50);
  }
}

const untilJob = (machine, id, pattern, milliseconds) =>
  eventually(() => pattern.test(jobLine(machine, id)), milliseconds, () => `${pattern}, got ${jobLine(machine, id)}`);

const readIfPresent = (file) => (fs.existsSync(file) ? fs.readFileSync(file, 'utf8') : '');

const recordedPids = (machine) => readIfPresent(path.join(machine.root, 'pids')).split('\n').filter(Boolean).map(Number);

function alive(pid) {
  try {
    return !/\) Z /.test(fs.readFileSync(`/proc/${pid}/stat`, 'utf8'));
  } catch (error) {
    if (error.code !== 'ENOENT') throw error;
    if (process.platform === 'linux') return false;
  }
  return spawnSync('ps', ['-p', String(pid)]).status === 0;
}

const hangingMeter = (root) => `echo $$ >> '${root}/pids'; sleep 45 & echo $! >> '${root}/pids'; wait`;

const meterAccount = (root, name, harness, command) =>
  `[accounts.${name}]\nharness = "${harness}"\nhome = "${path.join(root, name)}"\nmeter_command = ${JSON.stringify(command)}\n`;

const meterReporting = (remaining) =>
  `echo '${JSON.stringify({ windows: [{ window: '5h', remaining_fraction: remaining, reset_at: seconds() + 3600 }] })}'`;

Given('a daemon whose meter command and remote host both hang', { timeout: 60000 }, async function () {
  const machine = createMachine(this, (root) =>
    `[hosts.mini]\nssh = "bot@mini"\ncapabilities = ["browser"]\n${meterAccount(root, 'stuck', 'claude', hangingMeter(root))}`);
  script(machine, 'ssh', `case "$*" in
*"job add"*) echo job-remote-1 ;;
*"job list"*) echo $$ >> '${machine.root}/pids'; : > '${machine.root}/remote-polled'; exec sleep 45 ;;
*) exit 1 ;;
esac`);
  rel(machine, ['capability', 'add', 'worker', '--max', '1']);
  rel(machine, ['job', 'add', '--capability', 'browser', '--cwd', machine.root, '--', 'true']);
  startDaemon(machine);
  await eventually(() => recordedPids(machine).length >= 2, 10000, () => 'the meter command never started');
});

When('a local job is queued while both polls are still running', async function () {
  await pause(500);
  this.decoupledPolling.local = addJob(this.decoupledPolling, ['--capability', 'worker'], ['true']);
});

Then('the local job finishes within three seconds', { timeout: 60000 }, async function () {
  const machine = this.decoupledPolling;
  await untilJob(machine, machine.local, /status=finished/, 3000);
  await eventually(() => fs.existsSync(path.join(machine.root, 'remote-polled')), 20000, () => 'the remote host was never polled');
});

Given('one account whose meter command hangs and one whose meter command answers', function () {
  createMachine(this, (root) =>
    meterAccount(root, 'stuck', 'claude', hangingMeter(root)) + meterAccount(root, 'quick', 'codex', meterReporting(0.5)));
});

When('the meters are refreshed', { timeout: 60000 }, function () {
  const machine = this.decoupledPolling;
  const started = Date.now();
  machine.meters = rel(machine, ['meter', 'list', '--refresh']);
  assert.ok(Date.now() - started < 30000, 'the refresh waited for the hanging command to exit by itself');
});

Then('the hanging meter command and its children are terminated', async function () {
  const pids = recordedPids(this.decoupledPolling);
  assert.strictEqual(pids.length, 2);
  await eventually(() => !pids.some(alive), 3000, () => `still running: ${pids.filter(alive)}`);
});

Then('the answering account has a reading and the hanging account has an error', function () {
  const { meters } = this.decoupledPolling;
  assert.match(meters, /^quick:.*window=5h remaining=0\.50/m);
  assert.match(meters, /^stuck:.*last_error/m);
});

Then('the meters can be refreshed again', { timeout: 60000 }, function () {
  assert.match(rel(this.decoupledPolling, ['meter', 'list', '--refresh']), /^quick:.*window=5h remaining=0\.50/m);
});

const meteredTier = '[tiers.metered]\nharness = "codex"\nmodel = "stub-codex-model"\neffort = "medium"\n';

Given('two queued jobs on a tier whose only account is exhausted', function () {
  const machine = createMachine(this, (root) => meteredTier + meterAccount(root, 'seat', 'codex', meterReporting(0)));
  rel(machine, ['capability', 'add', 'worker', '--max', '4']);
  machine.waiting = [1, 2].map(() => addJob(machine, ['--capability', 'worker', '--tier', 'metered'], ['true']));
});

function meterWaits(machine) {
  const summary = rel(machine, ['stats', '--jsonl']).trim().split('\n').map((line) => JSON.parse(line)).find((entry) => entry.type === 'summary');
  assert.ok(summary, 'stats printed no summary');
  return summary.events_by_kind.meter_wait || 0;
}

function setReading(machine, remaining, resetAt) {
  const database = new DatabaseSync(machine.db);
  try {
    database.exec('PRAGMA busy_timeout = 10000');
    database.prepare('UPDATE usage_readings SET remaining_fraction = ?, reset_at = ?').run(remaining, resetAt);
  } finally {
    database.close();
  }
}

const resetText = (epoch) => new Date(epoch * 1000).toISOString().replace('.000Z', 'Z');

When('the daemon runs for many ticks', { timeout: 60000 }, async function () {
  const machine = this.decoupledPolling;
  startDaemon(machine);
  for (const id of machine.waiting) await untilJob(machine, id, /status=queued .*reason=".*min_remaining/, 20000);
  await pause(1500);
});

Then('one meter wait event is recorded', function () {
  assert.strictEqual(meterWaits(this.decoupledPolling), 1);
});

Then('a changed reset time records exactly one more', { timeout: 60000 }, async function () {
  const machine = this.decoupledPolling;
  machine.reset = seconds() + 7200;
  setReading(machine, 0, machine.reset);
  for (const id of machine.waiting) await untilJob(machine, id, new RegExp(resetText(machine.reset)), 10000);
  await pause(1000);
  assert.strictEqual(meterWaits(machine), 2);
});

Then('waiting again after a successful dispatch records exactly one more', { timeout: 60000 }, async function () {
  const machine = this.decoupledPolling;
  setReading(machine, 1, machine.reset);
  for (const id of machine.waiting) await untilJob(machine, id, /status=finished/, 20000);
  setReading(machine, 0, machine.reset);
  const again = addJob(machine, ['--capability', 'worker', '--tier', 'metered'], ['true']);
  await untilJob(machine, again, /status=queued .*reason=".*min_remaining/, 10000);
  await pause(1000);
  assert.strictEqual(meterWaits(machine), 3);
});

const parentSession = '11111111-2222-3333-4444-555555555555';
const wakeTier = '[tiers.cheap]\nharness = "claude"\nmodel = "stub-claude-model"\neffort = "medium"\n';

Given('a daemon with an exhausted and a healthy metered account and a parent session', function () {
  const machine = createMachine(this, (root) =>
    `prefer = ["empty", "full"]\n${meteredTier}${wakeTier}${meterAccount(root, 'empty', 'codex', `sleep 0.3; ${meterReporting(0)}`)}${meterAccount(root, 'full', 'codex', meterReporting(0.9))}`);
  script(machine, 'claude', `echo "$*" | tr '\\n' ' ' >> '${machine.root}/wakes'; echo >> '${machine.root}/wakes'`);
  const transcript = path.join(machine.root, 'parent.jsonl');
  fs.writeFileSync(transcript, `${JSON.stringify({ type: 'user', timestamp: new Date().toISOString(), message: { content: 'plan the work' } })}\n`);
  rel(machine, ['sessions', 'add', transcript, '--harness', 'claude', '--id', parentSession]);
  rel(machine, ['capability', 'add', 'worker', '--max', '1']);
  rel(machine, ['capability', 'add', 'long', '--max', '1']);
});

When('the parent session queues a metered job', function () {
  const machine = this.decoupledPolling;
  machine.metered = addJob(machine, ['--capability', 'worker', '--tier', 'metered', '--parent', parentSession], ['true']);
  startDaemon(machine, ['--lease', '2s']);
});

Then('the job runs on the healthy account and the parent session is woken once', { timeout: 60000 }, async function () {
  const machine = this.decoupledPolling;
  const wakes = () => readIfPresent(path.join(machine.root, 'wakes')).split('\n').filter((line) => line.includes(machine.metered));
  await untilJob(machine, machine.metered, /status=finished/, 20000);
  assert.match(jobLine(machine, machine.metered), / account=full( |$)/);
  await eventually(() => wakes().length > 0, 10000, () => 'the parent session was not woken');
  await pause(500);
  assert.strictEqual(wakes().length, 1);
});

Then('a job whose daemon died is reaped after its lease expires', { timeout: 60000 }, async function () {
  const machine = this.decoupledPolling;
  const long = addJob(machine, ['--capability', 'long'], ['/bin/sh', '-c', `echo $$ >> '${machine.root}/pids'; exec sleep 45`]);
  await untilJob(machine, long, /status=running/, 10000);
  await eventually(() => recordedPids(machine).length === 1, 10000, () => 'the long job never started');
  await stopDaemon(machine, 'SIGKILL');
  await pause(3500);
  startDaemon(machine, ['--lease', '2s']);
  await untilJob(machine, long, /status=failed .*lease expired/, 10000);
});
