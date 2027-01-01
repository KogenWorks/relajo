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
  buildDir = fs.mkdtempSync(path.join(os.tmpdir(), 'rel-cached-bin-'));
  relBinary = path.join(buildDir, 'rel');
  const built = spawnSync('go', ['build', '-o', relBinary, './cmd/rel'], { encoding: 'utf8' });
  assert.strictEqual(built.status, 0, built.stderr);
});

AfterAll(function () {
  fs.rmSync(buildDir, { recursive: true, force: true });
});

After(function () {
  if (this.cachedMeter) fs.rmSync(this.cachedMeter.root, { recursive: true, force: true });
});

function cachedMeter(world) {
  if (!world.cachedMeter) {
    const root = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), 'rel-cached-')));
    const home = path.join(root, 'home');
    fs.mkdirSync(path.join(home, '.config', 'relajo'), { recursive: true });
    fs.mkdirSync(path.join(root, 'bin'));
    const state = { root, db: path.join(root, 'relajo.db'), seats: [], env: { HOME: home, PATH: `${path.join(root, 'bin')}:/usr/bin:/bin` } };
    fs.writeFileSync(path.join(root, 'bin', 'agy'), `#!/bin/sh\ntouch '${path.join(root, 'agy.ran')}'\n`, { mode: 0o755 });
    world.cachedMeter = state;
  }
  return world.cachedMeter;
}

const marker = (state, name) => path.join(state.root, `${name}.ran`);

function writeSource(state, name, body) {
  fs.writeFileSync(path.join(state.root, `${name}.sh`), `touch '${marker(state, name)}'\n${body}\n`);
}

function reportingSource(state, name, percent) {
  const output = JSON.stringify({ windows: [{ window: '5h', remaining_fraction: percent / 100 }] });
  writeSource(state, name, `echo '${output}'`);
}

function rel(state, args) {
  const result = spawnSync(relBinary, args, { cwd: state.root, env: state.env, encoding: 'utf8', timeout: 30000 });
  assert.strictEqual(result.status, 0, `rel ${args.join(' ')}: ${result.error ?? ''}${result.stdout}${result.stderr}`);
  return result.stdout;
}

Given('a cached-meter seat {string} with a meter source reporting {int}% remaining', function (name, percent) {
  const state = cachedMeter(this);
  state.seats.push(name);
  reportingSource(state, name, percent);
  const accounts = state.seats.map((seat) =>
    `[accounts.${seat}]\nharness = "claude"\nmeter_command = "sh '${path.join(state.root, `${seat}.sh`)}'"\n`);
  fs.writeFileSync(path.join(state.env.HOME, '.config', 'relajo', 'config.toml'), [`db = "${state.db}"\n`, ...accounts].join(''));
  rel(state, ['capability', 'add', 'claude', '--max', '1']);
});

function withDatabase(state, work) {
  const database = new DatabaseSync(state.db);
  try {
    database.exec('PRAGMA busy_timeout = 10000');
    return work(database);
  } finally {
    database.close();
  }
}

const seconds = () => Math.floor(Date.now() / 1000);

Given('a cached-meter stored reading for {string} at {int}% taken {int} seconds ago', function (name, percent, age) {
  withDatabase(this.cachedMeter, (database) => database
    .prepare('INSERT INTO usage_readings (account, harness, window_name, remaining_fraction, reset_at, read_at) VALUES (?, ?, ?, ?, ?, ?)')
    .run(name, 'claude', 'five_hour', percent / 100, seconds() + 3600, seconds() - age));
});

Given('the cached-meter stored readings are aged by {int} seconds', function (age) {
  withDatabase(this.cachedMeter, (database) => database.prepare('UPDATE usage_readings SET read_at = read_at - ?').run(age));
});

async function serveUntil(state, condition) {
  const service = spawn(relBinary, ['serve', '--poll', '50ms'], { cwd: state.root, env: state.env, stdio: ['ignore', 'ignore', 'pipe'] });
  let log = '';
  service.stderr.on('data', (chunk) => { log += chunk; });
  const exited = new Promise((resolve) => service.on('close', resolve));
  try {
    const deadline = Date.now() + 30000;
    while (!condition(log)) {
      assert.ok(Date.now() < deadline, `service never reached the expected state:\n${log}`);
      await new Promise((resolve) => setTimeout(resolve, 100));
    }
  } finally {
    service.kill('SIGTERM');
    await exited;
  }
}

Given('the cached-meter service has stored the reading for {string}', { timeout: 60000 }, async function (name) {
  const state = this.cachedMeter;
  await serveUntil(state, () => withDatabase(state, (database) => database
    .prepare('SELECT COUNT(*) AS count FROM usage_readings WHERE account = ?').get(name).count) > 0);
});

Given('the cached-meter service has recorded the failure', { timeout: 60000 }, async function () {
  await serveUntil(this.cachedMeter, (log) => log.includes('seat-meter-broke'));
});

Given('the cached-meter source for {string} starts failing', function (name) {
  writeSource(this.cachedMeter, name, 'echo seat-meter-broke >&2\nexit 3');
});

Given('the cached-meter source for {string} recovers reporting {int}% remaining', function (name, percent) {
  reportingSource(this.cachedMeter, name, percent);
});

function clearMarkers(state) {
  for (const name of [...state.seats, 'agy']) fs.rmSync(marker(state, name), { force: true });
}

Given('the cached-meter run markers are cleared', function () {
  clearMarkers(this.cachedMeter);
});

When('the cached-meter list is run with {string}', function (flags) {
  const state = this.cachedMeter;
  clearMarkers(state);
  state.output = rel(state, ['meter', 'list', ...flags.split(' ').filter(Boolean)]);
});

Then('no cached-meter source was run', function () {
  const state = this.cachedMeter;
  const ran = [...state.seats, 'agy'].filter((name) => fs.existsSync(marker(state, name)));
  assert.deepStrictEqual(ran, [], state.output);
});

Then('the cached-meter source for {string} was run', function (name) {
  assert.ok(fs.existsSync(marker(this.cachedMeter, name)), this.cachedMeter.output);
});

function seatLine(state, name) {
  const line = state.output.split('\n').find((candidate) => candidate.startsWith(`${name}:`) && candidate.includes('remaining='));
  assert.ok(line, `missing ${name} in:\n${state.output}`);
  return line;
}

Then('the cached-meter line for {string} shows {string}', function (name, fragment) {
  const line = seatLine(this.cachedMeter, name);
  assert.ok(line.includes(fragment), `got ${line}, want it to contain ${fragment}`);
});

Then('the cached-meter line for {string} does not show {string}', function (name, fragment) {
  const line = seatLine(this.cachedMeter, name);
  assert.ok(!line.includes(fragment), `got ${line}, want it without ${fragment}`);
});

function jsonReading(state, name) {
  const found = JSON.parse(state.output).readings.find((reading) => reading.account === name);
  assert.ok(found, state.output);
  return found;
}

Then('the cached-meter JSON for {string} has remaining {int}%, stale {string} and no error', function (name, percent, stale) {
  const reading = jsonReading(this.cachedMeter, name);
  assert.strictEqual(reading.remaining, percent / 100);
  assert.strictEqual(String(reading.stale), stale);
  assert.strictEqual(reading.last_error, undefined);
});

Then('the cached-meter JSON for {string} has remaining {int}%, stale {string} and error {string}', function (name, percent, stale, error) {
  const reading = jsonReading(this.cachedMeter, name);
  assert.strictEqual(reading.remaining, percent / 100);
  assert.strictEqual(String(reading.stale), stale);
  assert.ok(String(reading.last_error).includes(error), this.cachedMeter.output);
});
