const { Given, When, Then, After, BeforeAll, AfterAll } = require('@cucumber/cucumber');
const assert = require('assert');
const fs = require('fs');
const os = require('os');
const path = require('path');
const { spawn, spawnSync } = require('child_process');

let buildDir;
let relBinary;

BeforeAll({ timeout: 600000 }, function () {
  buildDir = fs.mkdtempSync(path.join(os.tmpdir(), 'rel-moving-bin-'));
  relBinary = path.join(buildDir, 'rel');
  const built = spawnSync('go', ['build', '-o', relBinary, './cmd/rel'], { encoding: 'utf8' });
  assert.strictEqual(built.status, 0, built.stderr);
});

AfterAll(function () {
  fs.rmSync(buildDir, { recursive: true, force: true });
});

After({ timeout: 60000 }, async function () {
  const machine = this.movingDispatch;
  if (!machine) return;
  const { daemon } = machine;
  if (daemon && daemon.exitCode === null && daemon.signalCode === null) {
    const closed = new Promise((resolve) => daemon.on('close', resolve));
    daemon.kill('SIGTERM');
    await closed;
  }
  for (const id of machine.jobs) spawnRel(machine, ['job', 'stop', id]);
  for (const pid of readLines(path.join(machine.root, 'pids')).map(Number)) {
    try {
      process.kill(pid, 'SIGKILL');
    } catch (error) {
      if (error.code !== 'ESRCH') throw error;
    }
  }
  fs.rmSync(machine.root, { recursive: true, force: true, maxRetries: 20, retryDelay: 100 });
});

const pollMilliseconds = 500;
const dispatchSlackMilliseconds = 2000;
const parentSession = '99999999-2222-3333-4444-555555555555';

const pause = (milliseconds) => new Promise((resolve) => setTimeout(resolve, milliseconds));
const readLines = (file) => (fs.existsSync(file) ? fs.readFileSync(file, 'utf8').split('\n').filter(Boolean) : []);
const meterReading = () =>
  `echo '${JSON.stringify({ windows: [{ window: '5h', remaining_fraction: 0.9, reset_at: Math.floor(Date.now() / 1000) + 3600 }] })}'`;

function createMachine(world, config) {
  const root = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), 'rel-moving-')));
  const home = path.join(root, 'home');
  const bin = path.join(root, 'bin');
  fs.mkdirSync(path.join(home, '.config', 'relajo'), { recursive: true });
  fs.mkdirSync(bin);
  fs.writeFileSync(path.join(home, '.config', 'relajo', 'config.toml'), `db = "${path.join(root, 'relajo.db')}"\n${config(root)}`);
  const machine = { root, bin, jobs: [], log: '', env: { HOME: home, PATH: `${bin}:/usr/bin:/bin` } };
  world.movingDispatch = machine;
  return machine;
}

function spawnRel(machine, args) {
  return spawnSync(relBinary, args, { cwd: machine.root, env: machine.env, encoding: 'utf8', input: '', timeout: 60000 });
}

function rel(machine, args) {
  const result = spawnRel(machine, args);
  assert.strictEqual(result.status, 0, `rel ${args.join(' ')}: ${result.error ?? ''}${result.stdout}${result.stderr}`);
  return result.stdout;
}

function startDaemon(machine, extra = []) {
  machine.daemon = spawn(relBinary, ['serve', '--poll', `${pollMilliseconds}ms`, ...extra], { cwd: machine.root, env: machine.env, stdio: ['ignore', 'ignore', 'pipe'] });
  machine.daemon.stderr.on('data', (chunk) => { machine.log += chunk; });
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
  eventually(() => pattern.test(jobLine(machine, id)), milliseconds, () => `want ${pattern}, got ${jobLine(machine, id)}; daemon log: ${machine.log}`);

const notifications = (machine) => readLines(path.join(machine.root, 'notifications'));

Given('a serve daemon whose parent session never answers a notification', function () {
  const machine = createMachine(this, () => 'warm_after_minutes = 1\n');
  fs.writeFileSync(
    path.join(machine.bin, 'claude'),
    `#!/bin/sh\necho $$ >> '${machine.root}/pids'\necho "$*" | tr '\\n' ' ' >> '${machine.root}/notifications'\necho >> '${machine.root}/notifications'\nexec sleep 60\n`,
    { mode: 0o755 },
  );
  const transcript = path.join(machine.root, 'parent.jsonl');
  const fiveMinutesAgo = new Date(Date.now() - 5 * 60 * 1000).toISOString();
  fs.writeFileSync(transcript, `${JSON.stringify({ type: 'user', timestamp: fiveMinutesAgo, message: { content: 'plan the work' } })}\n`);
  rel(machine, ['sessions', 'add', transcript, '--harness', 'claude', '--id', parentSession]);
  rel(machine, ['capability', 'add', 'worker', '--max', '1']);
});

Given('a running job with a timeout and a queued job behind it on a capability of one', { timeout: 60000 }, async function () {
  const machine = this.movingDispatch;
  machine.timed = addJob(machine, ['--capability', 'worker', '--parent', parentSession], ['sleep', '60']);
  machine.next = addJob(machine, ['--capability', 'worker', '--parent', parentSession], ['true']);
  startDaemon(machine, ['--hang-timeout', '3s']);
  await untilJob(machine, machine.timed, /status=running/, 10000);
  assert.match(jobLine(machine, machine.next), /status=queued/);
});

When('the running job times out while a parent notification is still waiting', { timeout: 60000 }, async function () {
  const machine = this.movingDispatch;
  await eventually(() => notifications(machine).length > 0, 2000, () => `the parent was never notified; daemon log: ${machine.log}`);
  await untilJob(machine, machine.timed, /status=failed .*terminated by the hang guard/, 15000);
});

Then('the queued job dispatches within one poll cycle', { timeout: 60000 }, async function () {
  const machine = this.movingDispatch;
  await untilJob(machine, machine.next, /status=(running|finished)/, pollMilliseconds + dispatchSlackMilliseconds);
  await untilJob(machine, machine.next, /status=finished/, 10000);
});

const meterAccount = (root, name, harness, command) =>
  `[accounts.${name}]\nharness = "${harness}"\nhome = "${path.join(root, name)}"\nmeter_command = ${JSON.stringify(command)}\n`;

Given('a serve daemon with one failing, one killed and one healthy usage poll', { timeout: 60000 }, async function () {
  const machine = createMachine(this, (root) =>
    '[tiers.metered]\nharness = "codex"\nmodel = "stub-codex-model"\neffort = "medium"\n' +
    meterAccount(root, 'failing', 'codex', `: > '${root}/failing-polled'; exit 1`) +
    meterAccount(root, 'killed', 'codex', `: > '${root}/killed-polled'; kill -KILL $$`) +
    meterAccount(root, 'healthy', 'codex', meterReading()));
  rel(machine, ['capability', 'add', 'worker', '--max', '1']);
  startDaemon(machine);
  await eventually(
    () => ['failing', 'killed'].every((name) => fs.existsSync(path.join(machine.root, `${name}-polled`)) && machine.log.includes(`account ${name}: usage poll`)),
    15000,
    () => `the polls did not fail; daemon log: ${machine.log}`,
  );
});

When('jobs are queued for the healthy account after those polls failed', function () {
  const machine = this.movingDispatch;
  machine.healthyJobs = [1, 2].map(() => addJob(machine, ['--capability', 'worker', '--tier', 'metered'], ['true']));
});

Then('each of those jobs finishes without restarting the daemon', { timeout: 60000 }, async function () {
  const machine = this.movingDispatch;
  for (const id of machine.healthyJobs) {
    await untilJob(machine, id, /status=finished/, 10000);
  }
  assert.strictEqual(machine.daemon.exitCode, null);
});
