const { Given, When, Then, After, BeforeAll, AfterAll } = require('@cucumber/cucumber');
const assert = require('assert');
const fs = require('fs');
const os = require('os');
const path = require('path');
const { spawn, spawnSync } = require('child_process');

let buildDir;
let relBinary;

BeforeAll({ timeout: 600000 }, function () {
  buildDir = fs.mkdtempSync(path.join(os.tmpdir(), 'rel-bounded-bin-'));
  relBinary = path.join(buildDir, 'rel');
  const built = spawnSync('go', ['build', '-o', relBinary, './cmd/rel'], { encoding: 'utf8' });
  assert.strictEqual(built.status, 0, built.stderr);
});

AfterAll(function () {
  fs.rmSync(buildDir, { recursive: true, force: true });
});

After({ timeout: 60000 }, async function () {
  const machine = this.boundedJobs;
  if (!machine) return;
  await stopRunner(machine, 'SIGKILL');
  for (const name of machine.pidFiles) {
    for (const pid of recordedPids(machine, name)) {
      if (alive(pid)) process.kill(pid, 'SIGKILL');
    }
  }
  fs.rmSync(machine.root, { recursive: true, force: true, maxRetries: 20, retryDelay: 100 });
});

const pause = (milliseconds) => new Promise((resolve) => setTimeout(resolve, milliseconds));

function createMachine(world) {
  const root = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), 'rel-bounded-')));
  const home = path.join(root, 'home');
  fs.mkdirSync(path.join(home, '.config', 'relajo'), { recursive: true });
  fs.writeFileSync(path.join(home, '.config', 'relajo', 'config.toml'), `db = "${path.join(root, 'relajo.db')}"\n`);
  const machine = { root, env: { HOME: home, PATH: '/usr/bin:/bin' }, pidFiles: [] };
  rel(machine, ['capability', 'add', 'worker', '--max', '4']);
  world.boundedJobs = machine;
  return machine;
}

function rel(machine, args) {
  const result = spawnSync(relBinary, args, { cwd: machine.root, env: machine.env, encoding: 'utf8', input: '', timeout: 60000 });
  assert.strictEqual(result.status, 0, `rel ${args.join(' ')}: ${result.error ?? ''}${result.stdout}${result.stderr}`);
  return result.stdout;
}

function startRunner(machine, extra = []) {
  const runner = spawn(relBinary, ['serve', '--poll', '50ms', ...extra], { cwd: machine.root, env: machine.env, stdio: ['ignore', 'ignore', 'pipe'] });
  machine.runnerLog = '';
  runner.stderr.on('data', (chunk) => { machine.runnerLog += chunk; });
  machine.runner = runner;
}

const runnerEnded = (runner) => runner.exitCode !== null || runner.signalCode !== null;

async function stopRunner(machine, signal) {
  const { runner } = machine;
  if (!runner || runnerEnded(runner)) return;
  const closed = new Promise((resolve) => runner.on('close', resolve));
  runner.kill(signal);
  await closed;
}

function addShellJob(machine, name, body) {
  machine.pidFiles.push(name);
  const script = `echo $$ >> '${path.join(machine.root, name)}'; ${body}`;
  return rel(machine, ['job', 'add', '--capability', 'worker', '--cwd', machine.root, '--', '/bin/sh', '-c', script]).trim();
}

function recordedPids(machine, name) {
  const file = path.join(machine.root, name);
  return fs.existsSync(file) ? fs.readFileSync(file, 'utf8').split('\n').filter(Boolean).map(Number) : [];
}

function alive(pid) {
  const state = spawnSync('ps', ['-p', String(pid), '-o', 'stat='], { encoding: 'utf8' });
  return state.status === 0 && !state.stdout.trim().startsWith('Z');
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
  eventually(() => pattern.test(jobLine(machine, id)), milliseconds, () => `want ${pattern}, got ${jobLine(machine, id)}; runner log: ${machine.runnerLog}`);

const untilStarted = (machine, name) =>
  eventually(() => recordedPids(machine, name).length === 1, 10000, () => `job ${name} never started; runner log: ${machine.runnerLog}`);

const untilGone = (machine, name) =>
  eventually(() => !recordedPids(machine, name).some(alive), 5000, () => `job ${name} is still running`);

Given('a runner that was killed while a local job was running', { timeout: 60000 }, async function () {
  const machine = createMachine(this);
  machine.job = addShellJob(machine, 'orphan', 'exec sleep 45');
  startRunner(machine);
  await untilStarted(machine, 'orphan');
  await untilJob(machine, machine.job, /status=running/, 10000);
  await pause(500);
  await stopRunner(machine, 'SIGKILL');
});

Given('the process of that job has died', async function () {
  const machine = this.boundedJobs;
  process.kill(recordedPids(machine, 'orphan')[0], 'SIGKILL');
  await untilGone(machine, 'orphan');
  assert.match(jobLine(machine, machine.job), /status=running/);
});

When('the runner is started again', function () {
  startRunner(this.boundedJobs);
});

Then('the job is failed well before its lease expires', { timeout: 60000 }, async function () {
  const machine = this.boundedJobs;
  await untilJob(machine, machine.job, /status=failed/, 5000);
});

Given('a runner with a hang guard of two seconds', function () {
  startRunner(createMachine(this), ['--hang-timeout', '2s']);
});

When('it runs a silent job, a job that keeps writing past the guard and a short job', { timeout: 60000 }, async function () {
  const machine = this.boundedJobs;
  machine.silent = addShellJob(machine, 'silent', 'exec sleep 45');
  machine.busy = addShellJob(machine, 'busy', 'for step in 1 2 3 4 5 6 7 8; do echo step $step; sleep 0.5; done');
  machine.short = addShellJob(machine, 'short', 'echo done');
  await untilStarted(machine, 'silent');
});

Then('the silent job is failed and its processes are gone', { timeout: 60000 }, async function () {
  const machine = this.boundedJobs;
  await untilJob(machine, machine.silent, /status=failed/, 12000);
  await untilGone(machine, 'silent');
});

Then('the other two jobs are finished', { timeout: 60000 }, async function () {
  const machine = this.boundedJobs;
  await untilJob(machine, machine.busy, /status=finished/, 15000);
  await untilJob(machine, machine.short, /status=finished/, 5000);
});

Given('a runner with a running job that ignores the stop signal', { timeout: 60000 }, async function () {
  const machine = createMachine(this);
  machine.job = addShellJob(machine, 'stubborn', "trap '' TERM INT; while :; do sleep 1; done");
  startRunner(machine);
  await untilStarted(machine, 'stubborn');
  await pause(500);
});

When('the runner is told to stop', function () {
  this.boundedJobs.stopRequestedAt = Date.now();
  this.boundedJobs.runner.kill('SIGTERM');
});

Then('the runner exits cleanly within the drain bound', { timeout: 60000 }, async function () {
  const machine = this.boundedJobs;
  await eventually(() => runnerEnded(machine.runner), 20000, () => `the runner is still running; log: ${machine.runnerLog}`);
  assert.strictEqual(machine.runner.exitCode, 0, machine.runnerLog);
  assert.ok(Date.now() - machine.stopRequestedAt >= 1000, 'the job was given no time to exit by itself');
});

Then('the ignoring job is failed and its processes are gone', async function () {
  const machine = this.boundedJobs;
  assert.match(jobLine(machine, machine.job), /status=failed/);
  await untilGone(machine, 'stubborn');
});
