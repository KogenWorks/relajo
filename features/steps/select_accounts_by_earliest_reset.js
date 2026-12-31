const { Given, When, Then, After, BeforeAll, AfterAll } = require('@cucumber/cucumber');
const assert = require('assert');
const fs = require('fs');
const os = require('os');
const path = require('path');
const { spawn, spawnSync } = require('child_process');
const { DatabaseSync } = require('node:sqlite');

const hour = 3600;
const serviceDeadlineMilliseconds = 30000;

let buildDir;
let relBinary;

BeforeAll({ timeout: 600000 }, function () {
  buildDir = fs.mkdtempSync(path.join(os.tmpdir(), 'rel-seats-bin-'));
  relBinary = path.join(buildDir, 'rel');
  const built = spawnSync('go', ['build', '-o', relBinary, './cmd/rel'], { encoding: 'utf8' });
  assert.strictEqual(built.status, 0, built.stderr);
});

AfterAll(function () {
  fs.rmSync(buildDir, { recursive: true, force: true });
});

After(function () {
  if (this.seats) fs.rmSync(this.seats.root, { recursive: true, force: true });
});

function seconds() {
  return Math.floor(Date.now() / 1000);
}

function createSeats(context, names) {
  const root = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), 'rel-seats-')));
  const home = path.join(root, 'home');
  const db = path.join(root, 'relajo.db');
  fs.mkdirSync(path.join(home, '.config', 'relajo'), { recursive: true });
  const accounts = names.map((name) => `[accounts.${name}]\nharness = "claude"\nhome = "${path.join(root, name)}"\n`);
  const prefer = names.map((name) => `"${name}"`).join(', ');
  fs.writeFileSync(path.join(home, '.config', 'relajo', 'config.toml'), [
    `db = "${db}"\nprefer = [${prefer}]\n`,
    '[tiers.cheap]\nharness = "claude"\nmodel = "stub-claude-model"\n',
    ...accounts,
  ].join(''));
  context.seats = { root, db, names, env: { HOME: home, PATH: '/usr/bin:/bin' } };
  rel(context.seats, ['capability', 'add', 'claude', '--max', '1']);
}

function rel(seats, args, input = '') {
  const result = spawnSync(relBinary, args, { cwd: seats.root, env: seats.env, encoding: 'utf8', input, timeout: 30000 });
  assert.strictEqual(result.status, 0, `rel ${args.join(' ')}: ${result.error ?? ''}${result.stdout}${result.stderr}`);
  return result.stdout;
}

function withDatabase(seats, work) {
  const database = new DatabaseSync(seats.db);
  try {
    database.exec('PRAGMA busy_timeout = 10000');
    work(database);
  } finally {
    database.close();
  }
}

function seedSeat(seats, account, short, weekly, weeklyReset) {
  withDatabase(seats, (database) => {
    database.prepare('DELETE FROM usage_readings WHERE account = ?').run(account);
    const insert = database.prepare(`INSERT INTO usage_readings (account, harness, window_name, remaining_fraction, reset_at, read_at)
      VALUES (?, 'claude', ?, ?, ?, ?)`);
    insert.run(account, 'five_hour', short / 100, seconds() + 3 * hour, seconds());
    insert.run(account, 'seven_day', weekly / 100, weeklyReset, seconds());
  });
}

function setWeeklyReset(seats, account, resetAt) {
  withDatabase(seats, (database) => {
    database.prepare("UPDATE usage_readings SET reset_at = ? WHERE account = ? AND window_name = 'seven_day'").run(resetAt, account);
  });
}

function jobLine(seats, id) {
  return rel(seats, ['job', 'list']).split('\n').find((line) => line.startsWith(`${id}:`)) ?? '';
}

async function serveUntil(seats, done) {
  const service = spawn(relBinary, ['serve', '--poll', '50ms'], { cwd: seats.root, env: seats.env, stdio: ['ignore', 'ignore', 'pipe'] });
  let log = '';
  service.stderr.on('data', (chunk) => { log += chunk; });
  const exited = new Promise((resolve) => service.on('close', resolve));
  try {
    const deadline = Date.now() + serviceDeadlineMilliseconds;
    while (!done(jobLine(seats, seats.job))) {
      assert.ok(Date.now() < deadline, `job ${seats.job} did not settle: ${jobLine(seats, seats.job)}\n${log}`);
      await new Promise((resolve) => setTimeout(resolve, 100));
    }
  } finally {
    service.kill('SIGTERM');
    await exited;
  }
  seats.log = log;
}

const ended = (line) => /status=(finished|failed)/.test(line);
const settled = (line) => ended(line) || /status=queued .*reason=/.test(line);

Given('two claude seats preferred as {string} then {string}', function (first, second) {
  createSeats(this, [first, second]);
});

Given('a single claude seat {string}', function (name) {
  createSeats(this, [name]);
});

Given('seat {string} has {int}% short-window and {int}% weekly remaining, resetting weekly in {int} hours', function (name, short, weekly, hours) {
  seedSeat(this.seats, name, short, weekly, seconds() + hours * hour);
});

Given('seat {string} has {int}% short-window and {int}% weekly remaining, with no weekly reset', function (name, short, weekly) {
  seedSeat(this.seats, name, short, weekly, 0);
});

When('seat {string} now resets weekly in {int} hours', function (name, hours) {
  setWeeklyReset(this.seats, name, seconds() + hours * hour);
});

When('both seats now reset weekly at the same moment', function () {
  const moment = seconds() + 60 * hour;
  for (const name of this.seats.names) setWeeklyReset(this.seats, name, moment);
});

When('both seats now have no reset timestamp', function () {
  for (const name of this.seats.names) setWeeklyReset(this.seats, name, 0);
});

When('a queued claude job is dispatched by the service', { timeout: 60000 }, async function () {
  const seats = this.seats;
  seats.job = rel(seats, ['job', 'add', '--capability', 'claude', '--tier', 'cheap', '--cwd', seats.root, '--', '/bin/sh', '-c', 'true']).trim();
  await serveUntil(seats, settled);
});

When('the service runs until the waiting job ends', { timeout: 60000 }, async function () {
  await serveUntil(this.seats, ended);
});

Then('the job ran on seat {string}', function (name) {
  const line = jobLine(this.seats, this.seats.job);
  assert.match(line, /status=finished/);
  assert.match(line, new RegExp(` account=${name}( |$)`));
});

Then('the job waits below min_remaining {float}', function (floor) {
  const line = jobLine(this.seats, this.seats.job);
  assert.match(line, /status=queued/);
  assert.ok(line.includes(`below min_remaining=${floor.toFixed(2)}`), line);
});

Then('the dispatch log names seat {string} with reason {string}', function (name, reason) {
  const line = this.seats.log.split('\n').find((candidate) => candidate.includes(`job ${this.seats.job} dispatched`));
  assert.ok(line, this.seats.log);
  assert.ok(line.includes(`account=${name}`), line);
  assert.ok(line.includes(reason), line);
});

Then('the meter list names seat {string} as selected with reason {string}', function (name, reason) {
  const output = rel(this.seats, ['meter', 'list']);
  const lines = output.split('\n').filter((line) => line.includes('selected'));
  assert.strictEqual(lines.length, 1, output);
  assert.ok(lines[0].startsWith(`${name}:`) && lines[0].includes(reason), output);
});

function fleetViews(seats) {
  const call = { jsonrpc: '2.0', id: 1, method: 'tools/call', params: { name: 'relajo_fleet', arguments: {} } };
  const tool = JSON.parse(rel(seats, ['mcp'], `${JSON.stringify(call)}\n`).trim()).result.content[0].text;
  const tier = rel(seats, ['fleet', '--jsonl']).trim().split('\n').map((line) => JSON.parse(line))
    .find((record) => record.type === 'tier' && record.name === 'cheap');
  return { texts: [rel(seats, ['fleet']), tool], tier };
}

Then('the fleet snapshot names seat {string} as selected with reason {string}', function (name, reason) {
  const views = fleetViews(this.seats);
  for (const text of views.texts) {
    const line = text.split('\n').find((candidate) => candidate.includes('selected'));
    assert.ok(line && line.includes(`account=${name}`) && line.includes(reason), text);
  }
  assert.strictEqual(views.tier.selected_account, name, JSON.stringify(views.tier));
  assert.ok(views.tier.selection_reason.includes(reason), JSON.stringify(views.tier));
});

Then('the dispatch log has no selection reason', function () {
  const line = this.seats.log.split('\n').find((candidate) => candidate.includes(`job ${this.seats.job} dispatched`));
  assert.ok(line, this.seats.log);
  assert.ok(line.endsWith(`job ${this.seats.job} dispatched capability=claude tier=cheap`), line);
});

Then('no inspection output mentions a selected seat', function () {
  const views = fleetViews(this.seats);
  for (const output of [rel(this.seats, ['meter', 'list']), ...views.texts, JSON.stringify(views.tier)]) {
    assert.ok(!output.includes('selected') && !output.includes('selection'), output);
  }
});
