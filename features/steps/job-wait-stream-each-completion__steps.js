const { Given, When, Then, After, BeforeAll, AfterAll } = require('@cucumber/cucumber');
const assert = require('node:assert/strict');
const { spawn, spawnSync } = require('node:child_process');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');

const P = 'job-wait-stream:';
let buildDir;

BeforeAll({ timeout: 600000 }, function () {
  buildDir = fs.mkdtempSync(path.join(os.tmpdir(), 'rel-wait-stream-bin-'));
  const built = spawnSync('go', ['build', '-o', path.join(buildDir, 'rel'), './cmd/rel'], { encoding: 'utf8' });
  assert.equal(built.status, 0, built.stderr);
});

AfterAll(function () {
  if (buildDir) fs.rmSync(buildDir, { recursive: true, force: true });
});

After(async function () {
  const world = this.jobWaitStream;
  if (!world) return;
  world.ids.forEach((_, index) => fs.writeFileSync(world.gate(index + 1), ''));
  if (world.wait) world.wait.child.kill('SIGKILL');
  await Promise.all(world.runners.map((runner) => runner.closed));
  fs.rmSync(world.root, { recursive: true, force: true, maxRetries: 10, retryDelay: 200 });
});

function rel(world, args) {
  const result = spawnSync(world.bin, ['--db', world.db, ...args], { cwd: world.root, env: world.env, encoding: 'utf8', timeout: 30000 });
  assert.equal(result.status, 0, `rel ${args.join(' ')}: ${result.stdout}${result.stderr}`);
  return result.stdout;
}

function start(world, args) {
  const child = spawn(world.bin, ['--db', world.db, ...args], { cwd: world.root, env: world.env });
  const process = { child, output: '', status: null };
  child.stdout.on('data', (chunk) => { process.output += chunk; });
  child.stderr.on('data', (chunk) => { process.output += chunk; });
  process.closed = new Promise((resolve) => child.on('close', (status) => {
    process.status = status;
    resolve();
  }));
  return process;
}

async function until(condition, describe) {
  const deadline = Date.now() + 20000;
  while (!condition()) {
    assert.ok(Date.now() < deadline, describe());
    await new Promise((resolve) => setTimeout(resolve, 20));
  }
}

const answer = (number) => `answer-of-job-${number}`;
const runningJobs = (world) => rel(world, ['job', 'list', '--status', 'running']);
const occurrences = (text, part) => text.split(part).length - 1;

async function startJobs(scenario, firstExitCode) {
  const root = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), 'rel-wait-stream-')));
  const world = {
    root,
    bin: path.join(buildDir, 'rel'),
    db: path.join(root, 'relajo.db'),
    env: { HOME: root, PATH: '/usr/bin:/bin' },
    gate: (number) => path.join(root, `gate-${number}`),
    ids: [],
    runners: [],
  };
  scenario.jobWaitStream = world;
  rel(world, ['capability', 'add', 'default', '--max', '3']);
  for (const number of [1, 2, 3]) {
    const code = number === 1 ? firstExitCode : 0;
    const script = `while [ ! -f '${world.gate(number)}' ]; do sleep 0.05; done; printf 'answer-of-job-%s' ${number}; exit ${code}`;
    const id = rel(world, ['job', 'add', '--capability', 'default', '--cwd', root, '--', 'sh', '-c', script]).trim().split('\n')[0];
    world.ids.push(id);
    world.runners.push(start(world, ['job', 'run', id]));
  }
  for (const number of [1, 2, 3]) {
    await until(() => runningJobs(world).includes(world.ids[number - 1]), () => `job ${number} never started: ${runningJobs(world)}`);
  }
}

function startWait(world, numbers, flags = []) {
  world.wait = start(world, ['job', 'wait', ...numbers.map((number) => world.ids[number - 1]), '--timeout', '60s', ...flags]);
}

Given(`${P} three running jobs with different run times`, { timeout: 60000 }, async function () {
  await startJobs(this, 0);
});

Given(`${P} three running jobs where job 1 exits with {int}`, { timeout: 60000 }, async function (code) {
  await startJobs(this, code);
});

When(`${P} I wait on all three`, function () {
  startWait(this.jobWaitStream, [1, 2, 3]);
});

When(`${P} I wait on any of the three`, function () {
  startWait(this.jobWaitStream, [1, 2, 3], ['--any']);
});

When(`${P} I wait on job {int} only`, function (number) {
  startWait(this.jobWaitStream, [number]);
});

When(`${P} job {int} finishes`, { timeout: 30000 }, async function (number) {
  const world = this.jobWaitStream;
  fs.writeFileSync(world.gate(number), '');
  await world.runners[number - 1].closed;
});

Then(`${P} the result of job {int} is printed while the wait keeps running`, { timeout: 30000 }, async function (number) {
  const { wait } = this.jobWaitStream;
  await until(() => wait.output.includes(answer(number)), () => `job ${number} not reported: ${wait.output}`);
  assert.equal(wait.status, null, `wait exited early: ${wait.output}`);
});

Then(`${P} nothing is printed yet for jobs {string}`, function (numbers) {
  const world = this.jobWaitStream;
  for (const number of numbers.split(' ')) {
    const id = world.ids[number - 1];
    assert.ok(!world.wait.output.includes(id), `job ${number} already printed: ${world.wait.output}`);
  }
});

Then(`${P} the wait exits with {int}`, { timeout: 30000 }, async function (code) {
  const { wait } = this.jobWaitStream;
  await until(() => wait.status !== null, () => `wait still running: ${wait.output}`);
  assert.equal(wait.status, code, wait.output);
});

Then(`${P} each result is printed exactly once`, function () {
  const { output } = this.jobWaitStream.wait;
  for (const number of [1, 2, 3]) assert.equal(occurrences(output, answer(number)), 1, output);
});

Then(`${P} the result of job {int} is printed exactly once`, function (number) {
  const { output } = this.jobWaitStream.wait;
  assert.equal(occurrences(output, answer(number)), 1, output);
});

Then(`${P} jobs {string} are reported as running`, function (numbers) {
  const world = this.jobWaitStream;
  for (const number of numbers.split(' ')) {
    const line = `job=${world.ids[number - 1]} status=running`;
    assert.ok(world.wait.output.includes(line), `missing ${line}: ${world.wait.output}`);
  }
});
