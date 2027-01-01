const { Given, When, Then, After, BeforeAll, AfterAll } = require('@cucumber/cucumber');
const assert = require('assert');
const fs = require('fs');
const os = require('os');
const path = require('path');
const { spawn, spawnSync } = require('child_process');
const { DatabaseSync } = require('node:sqlite');

const hour = 3600;

let buildDir;
let relBinary;

BeforeAll({ timeout: 600000 }, function () {
  buildDir = fs.mkdtempSync(path.join(os.tmpdir(), 'rel-poll-bin-'));
  relBinary = path.join(buildDir, 'rel');
  const built = spawnSync('go', ['build', '-o', relBinary, './cmd/rel'], { encoding: 'utf8' });
  assert.strictEqual(built.status, 0, built.stderr);
});

AfterAll(function () {
  fs.rmSync(buildDir, { recursive: true, force: true });
});

After(function () {
  if (this.polled) fs.rmSync(this.polled.root, { recursive: true, force: true });
});

const seconds = () => Math.floor(Date.now() / 1000);

function polled(world) {
  if (!world.polled) {
    const root = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), 'rel-poll-')));
    const home = path.join(root, 'home');
    const bin = path.join(root, 'bin');
    fs.mkdirSync(path.join(home, '.config', 'relajo'), { recursive: true });
    fs.mkdirSync(bin);
    world.polled = { root, bin, db: path.join(root, 'relajo.db'), seats: [], env: { HOME: home, PATH: `${bin}:/usr/bin:/bin` } };
  }
  return world.polled;
}

function addSeat(world, harness, name, extra) {
  const state = polled(world);
  state.seats.push({ harness, name, extra });
  writeConfig(state);
}

function writeConfig(state) {
  const prefer = state.seats.map((seat) => `"${seat.name}"`).join(', ');
  const accounts = state.seats.map((seat) =>
    `[accounts.${seat.name}]\nharness = "${seat.harness}"\nhome = "${path.join(state.root, seat.name)}"\n${seat.extra}`);
  fs.writeFileSync(path.join(state.env.HOME, '.config', 'relajo', 'config.toml'), [
    `db = "${state.db}"\nprefer = [${prefer}]\n`,
    '[tiers.claude]\nharness = "claude"\nmodel = "stub-claude-model"\n',
    '[tiers.codex]\nharness = "codex"\nmodel = "stub-codex-model"\n',
    ...accounts,
  ].join(''));
}

const meterCommand = (command) => `meter_command = ${JSON.stringify(command)}\n`;

Given('a polled {word} seat {string} reading its home with {int}% short-window and {int}% weekly remaining, resetting weekly in {int} hours',
  function (harness, name, short, weekly, hours) {
    addSeat(this, harness, name, '');
    const home = path.join(this.polled.root, name);
    const shortReset = seconds() + 3 * hour;
    const weeklyReset = seconds() + hours * hour;
    const timestamp = new Date().toISOString();
    const event = harness === 'claude'
      ? { type: 'rate_limit_event', timestamp, unifiedWindows: {
        five_hour: { utilization: (100 - short) / 100, resetsAt: shortReset },
        seven_day: { utilization: (100 - weekly) / 100, resetsAt: weeklyReset },
      } }
      : { timestamp, rate_limits: {
        primary: { used_percent: 100 - short, window_minutes: 300, resets_at: shortReset },
        secondary: { used_percent: 100 - weekly, window_minutes: 10080, resets_at: weeklyReset },
      } };
    fs.mkdirSync(path.join(home, 'sessions'), { recursive: true });
    fs.writeFileSync(path.join(home, 'sessions', 'meter.jsonl'), `${JSON.stringify(event)}\n`);
  });

Given('a polled {word} seat {string} with a meter command reporting {int}% short-window and {int}% weekly remaining, resetting weekly in {int} hours',
  function (harness, name, short, weekly, hours) {
    const state = polled(this);
    const file = path.join(state.root, `${name}.json`);
    fs.writeFileSync(file, JSON.stringify({ windows: [
      { window: '5h', remaining_fraction: short / 100, reset_at: seconds() + 3 * hour },
      { window: 'weekly', remaining_fraction: weekly / 100, reset_at: new Date((seconds() + hours * hour) * 1000).toISOString() },
    ] }));
    addSeat(this, harness, name, meterCommand(`cat '${file}'`));
  });

Given('a polled claude seat {string} with the meter command {string}', function (name, command) {
  addSeat(this, 'claude', name, meterCommand(command));
});

Given('the agy command reports {int}% weekly remaining for Gemini models', function (weekly) {
  const output = { command: { data: { groups: [{ name: 'Gemini Models', buckets: [
    { window: 'weekly', remaining_fraction: weekly / 100, reset_time: new Date((seconds() + 100 * hour) * 1000).toISOString() },
  ] }] } } };
  fs.writeFileSync(path.join(polled(this).bin, 'agy'), `#!/bin/sh\necho '${JSON.stringify(output)}'\n`, { mode: 0o755 });
});

function rel(state, args) {
  const result = spawnSync(relBinary, args, { cwd: state.root, env: state.env, encoding: 'utf8', timeout: 30000 });
  assert.strictEqual(result.status, 0, `rel ${args.join(' ')}: ${result.error ?? ''}${result.stdout}${result.stderr}`);
  return result.stdout;
}

When('the service polls usage and dispatches a {word} job', { timeout: 60000 }, async function (harness) {
  const state = this.polled;
  rel(state, ['capability', 'add', harness, '--max', '1']);
  state.job = rel(state, ['job', 'add', '--capability', harness, '--tier', harness, '--cwd', state.root, '--', '/bin/sh', '-c', 'true']).trim();
  const service = spawn(relBinary, ['serve', '--poll', '50ms'], { cwd: state.root, env: state.env, stdio: ['ignore', 'ignore', 'pipe'] });
  let log = '';
  service.stderr.on('data', (chunk) => { log += chunk; });
  const exited = new Promise((resolve) => service.on('close', resolve));
  try {
    const deadline = Date.now() + 30000;
    for (;;) {
      state.jobLine = rel(state, ['job', 'list']).split('\n').find((line) => line.startsWith(`${state.job}:`)) ?? '';
      if (/status=(finished|failed)/.test(state.jobLine)) break;
      assert.ok(Date.now() < deadline, `job did not end: ${state.jobLine}\n${log}`);
      await new Promise((resolve) => setTimeout(resolve, 100));
    }
  } finally {
    service.kill('SIGTERM');
    await exited;
  }
});

Then('the polled job ran on seat {string}', function (name) {
  assert.match(this.polled.jobLine, /status=finished/);
  assert.match(this.polled.jobLine, new RegExp(` account=${name}( |$)`));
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

Then('the database holds {string} at {int}% and {string} at {int}% for seat {string}', function (short, shortPercent, weekly, weeklyPercent, name) {
  const rows = withDatabase(this.polled, (database) => database
    .prepare('SELECT window_name, remaining_fraction, reset_at FROM usage_readings WHERE account = ?').all(name));
  const got = Object.fromEntries(rows.map((row) => [row.window_name, Math.round(row.remaining_fraction * 100)]));
  assert.deepStrictEqual(got, { [short]: shortPercent, [weekly]: weeklyPercent });
  assert.ok(rows.every((row) => row.reset_at > seconds()), JSON.stringify(rows));
});

When('the stored readings are cleared', function () {
  withDatabase(this.polled, (database) => database.exec('DELETE FROM usage_readings'));
});

When('the meter list is inspected', function () {
  this.polled.meters = rel(this.polled, ['meter', 'list', '--refresh']);
});

function meterLine(state, name, fragment) {
  const found = state.meters.split('\n').some((line) => line.startsWith(`${name}:`) && line.includes(fragment));
  assert.ok(found, `missing ${name} ${fragment} in:\n${state.meters}`);
}

Then('the meter list shows seat {string} window {string} at {string} and window {string} at {string}', function (name, short, shortRemaining, weekly, weeklyRemaining) {
  meterLine(this.polled, name, `window=${short} remaining=${shortRemaining} reset=2`);
  meterLine(this.polled, name, `window=${weekly} remaining=${weeklyRemaining} reset=2`);
});

Then('the meter list shows seat {string} as unknown', function (name) {
  meterLine(this.polled, name, 'remaining=unknown');
});

Then('the meter list selects seat {string}', function (name) {
  meterLine(this.polled, name, 'selected reason=');
});

Then('the meter list has a line for {string} containing {string}', function (name, fragment) {
  meterLine(this.polled, name, fragment);
});

Then('the meter list ends with {string}', function (summary) {
  assert.strictEqual(this.polled.meters.trim().split('\n').pop(), summary, this.polled.meters);
});
