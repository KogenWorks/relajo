const { Given, When, Then, After, BeforeAll, AfterAll } = require('@cucumber/cucumber');
const assert = require('assert');
const fs = require('fs');
const os = require('os');
const path = require('path');
const { spawn, spawnSync } = require('child_process');

let buildDir;
let relBinary;

BeforeAll({ timeout: 600000 }, function () {
  buildDir = fs.mkdtempSync(path.join(os.tmpdir(), 'rel-wake-bin-'));
  relBinary = path.join(buildDir, 'rel');
  const built = spawnSync('go', ['build', '-o', relBinary, './cmd/rel'], { encoding: 'utf8' });
  assert.strictEqual(built.status, 0, built.stderr);
});

AfterAll(function () {
  fs.rmSync(buildDir, { recursive: true, force: true });
});

After({ timeout: 30000 }, async function () {
  const world = this.instantWake;
  if (!world) return;
  const { daemon } = world;
  if (daemon && daemon.exitCode === null && daemon.signalCode === null) {
    const closed = new Promise((resolve) => daemon.on('close', resolve));
    daemon.kill('SIGTERM');
    await closed;
  }
  fs.rmSync(world.root, { recursive: true, force: true, maxRetries: 10, retryDelay: 200 });
});

const pause = (milliseconds) => new Promise((resolve) => setTimeout(resolve, milliseconds));

function rel(world, args) {
  const result = spawnSync(relBinary, args, { cwd: world.root, env: world.env, encoding: 'utf8', input: '', timeout: 30000 });
  assert.strictEqual(result.status, 0, `rel ${args.join(' ')}: ${result.error ?? ''}${result.stdout}${result.stderr}`);
  return result.stdout;
}

async function eventually(check, milliseconds, describe) {
  const deadline = Date.now() + milliseconds;
  while (!check()) {
    assert.ok(Date.now() < deadline, `timed out: ${describe()}`);
    await pause(50);
  }
}

async function startRunner(world, databaseDirectory, poll) {
  world.root = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), 'rel-wake-')));
  const home = path.join(world.root, 'home');
  const directory = path.join(world.root, databaseDirectory);
  fs.mkdirSync(path.join(home, '.config', 'relajo'), { recursive: true });
  fs.mkdirSync(directory, { recursive: true });
  const database = path.join(directory, 'relajo.db');
  fs.writeFileSync(path.join(home, '.config', 'relajo', 'config.toml'), `db = "${database}"\n`);
  world.env = { HOME: home, PATH: '/usr/bin:/bin' };
  rel(world, ['capability', 'add', 'worker', '--max', '1']);
  let output = '';
  world.daemon = spawn(relBinary, ['serve', '--poll', poll], { cwd: world.root, env: world.env, stdio: ['ignore', 'pipe', 'pipe'] });
  world.daemon.stdout.on('data', (data) => { output += data; });
  world.daemon.stderr.on('data', (data) => { output += data; });
  await eventually(() => output.includes('started'), 20000, () => `the runner did not start: ${output}`);
  await pause(1000);
}

Given('a background runner that polls only every {int} seconds', { timeout: 60000 }, async function (seconds) {
  this.instantWake = {};
  await startRunner(this.instantWake, 'data', `${seconds}s`);
});

Given('a background runner whose database path is too long for a Unix socket', { timeout: 60000 }, async function () {
  this.instantWake = {};
  await startRunner(this.instantWake, 'long-directory-name-'.repeat(6), '100ms');
});

When('a local job is added', function () {
  const world = this.instantWake;
  world.job = rel(world, ['job', 'add', '--capability', 'worker', '--cwd', world.root, '--', 'true']).trim();
});

Then('the job finishes within {int} seconds', { timeout: 30000 }, async function (seconds) {
  const world = this.instantWake;
  const line = () => rel(world, ['job', 'list']).split('\n').find((entry) => entry.startsWith(`${world.job}:`)) ?? '';
  await eventually(() => /status=finished/.test(line()), seconds * 1000, () => `the job did not finish: ${line()}`);
});
