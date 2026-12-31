const { Given, When, Then, After, BeforeAll, AfterAll } = require('@cucumber/cucumber');
const assert = require('assert');
const fs = require('fs');
const os = require('os');
const path = require('path');
const { spawnSync } = require('child_process');
const { DatabaseSync } = require('node:sqlite');

const hour = 3600;
const harnesses = ['claude', 'codex'];

let buildDir;
let relBinary;

BeforeAll({ timeout: 600000 }, function () {
  buildDir = fs.mkdtempSync(path.join(os.tmpdir(), 'rel-pool-bin-'));
  relBinary = path.join(buildDir, 'rel');
  const built = spawnSync('go', ['build', '-o', relBinary, './cmd/rel'], { encoding: 'utf8' });
  assert.strictEqual(built.status, 0, built.stderr);
});

AfterAll(function () {
  fs.rmSync(buildDir, { recursive: true, force: true });
});

After({ timeout: 60000 }, function () {
  if (!this.pool) return;
  if (this.pool.job) run(this.pool, ['job', 'stop', this.pool.job]);
  fs.rmSync(this.pool.root, { recursive: true, force: true, maxRetries: 20, retryDelay: 100 });
});

const seconds = () => Math.floor(Date.now() / 1000);
const model = (harness) => `stub-${harness}-model`;

function run(pool, args, input = '') {
  return spawnSync(relBinary, args, { cwd: pool.root, env: pool.env, encoding: 'utf8', input, timeout: 30000 });
}

function rel(pool, args, input) {
  const result = run(pool, args, input);
  assert.strictEqual(result.status, 0, `rel ${args.join(' ')}: ${result.error ?? ''}${result.stdout}${result.stderr}`);
  return result.stdout;
}

function createPool(world, tier) {
  const root = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), 'rel-pool-')));
  const home = path.join(root, 'home');
  const bin = path.join(root, 'bin');
  const started = path.join(root, 'started');
  fs.mkdirSync(path.join(home, '.config', 'relajo'), { recursive: true });
  fs.mkdirSync(bin);
  for (const harness of harnesses) {
    fs.writeFileSync(path.join(bin, harness), `#!/bin/sh\necho "$(echo "${harness} $*" | tr '\\n' ' ')" >> '${started}'\n`, { mode: 0o755 });
  }
  fs.writeFileSync(path.join(home, '.config', 'relajo', 'config.toml'), `db = "${path.join(root, 'relajo.db')}"\n${tier}`);
  world.pool = { root, started, db: path.join(root, 'relajo.db'), env: { HOME: home, PATH: `${bin}:/usr/bin:/bin` } };
  rel(world.pool, ['job', 'list']);
}

const candidate = (tier, harness, extra = '') =>
  `[[tiers.${tier}.candidates]]\nharness = "${harness}"\nmodel = "${model(harness)}"\neffort = "medium"\n${extra}`;

Given('a pool tier {string} listing {string} then {string}', function (tier, first, second) {
  createPool(this, candidate(tier, first) + candidate(tier, second));
});

Given('a pool tier {string} listing {string} needing capability {string} then {string}', function (tier, first, capability, second) {
  createPool(this, candidate(tier, first, `capability = "${capability}"\n`) + candidate(tier, second));
});

Given('a restricted single-candidate tier {string} listing only {string}', function (tier, harness) {
  createPool(this, `[tiers.${tier}]\nharness = "${harness}"\nmodel = "${model(harness)}"\n`);
});

Given('a restricted one-entry pool tier {string} listing only {string}', function (tier, harness) {
  createPool(this, candidate(tier, harness));
});

function seed(pool, harness, remaining, weeklyReset) {
  const database = new DatabaseSync(pool.db);
  try {
    database.exec('PRAGMA busy_timeout = 10000');
    const insert = database.prepare(`INSERT INTO usage_readings (account, harness, window_name, remaining_fraction, reset_at, read_at)
      VALUES (?, ?, ?, ?, ?, ?)`);
    const [short, weekly] = harness === 'claude' ? ['five_hour', 'seven_day'] : ['5h', 'weekly'];
    insert.run(harness, harness, short, remaining / 100, seconds() + 3 * hour, seconds());
    insert.run(harness, harness, weekly, remaining / 100, weeklyReset, seconds());
  } finally {
    database.close();
  }
}

Given('the pool account {string} has {int}% remaining resetting weekly in {int} hours', function (harness, remaining, hours) {
  seed(this.pool, harness, remaining, seconds() + hours * hour);
});

Given('both pool accounts have {int}% remaining with the same weekly reset', function (remaining) {
  const reset = seconds() + 60 * hour;
  for (const harness of harnesses) seed(this.pool, harness, remaining, reset);
});

Given('both pool accounts have {int}% remaining with no weekly reset', function (remaining) {
  for (const harness of harnesses) seed(this.pool, harness, remaining, 0);
});

function mcpSpawn(pool, args) {
  const call = { jsonrpc: '2.0', id: 1, method: 'tools/call', params: { name: 'relajo_spawn', arguments: args } };
  const { result } = JSON.parse(rel(pool, ['mcp'], `${JSON.stringify(call)}\n`).trim());
  assert.ok(!result.isError, result.content[0].text);
  return result.content[0].text.split('\n')[0];
}

const jobLine = (pool) => rel(pool, ['job', 'list']).split('\n').find((line) => line.startsWith(`${pool.job}:`)) ?? '';

async function settle(pool) {
  const deadline = Date.now() + 30000;
  for (;;) {
    const line = jobLine(pool);
    if (/status=(finished|failed)/.test(line) || /status=queued .*reason=/.test(line)) return;
    assert.ok(Date.now() < deadline, `job did not settle: ${line}`);
    await new Promise((resolve) => setTimeout(resolve, 100));
  }
}

When('a worker is spawned on pool tier {string}', { timeout: 60000 }, async function (tier) {
  this.pool.job = mcpSpawn(this.pool, { task: 'pool task', tier, cwd: this.pool.root });
  await settle(this.pool);
});

When('a worker is spawned on the default pool tier', { timeout: 60000 }, async function () {
  this.pool.job = mcpSpawn(this.pool, { task: 'pool task', cwd: this.pool.root });
  await settle(this.pool);
});

When('a background {string} session is started on pool tier {string}', { timeout: 60000 }, async function (harness, tier) {
  this.pool.job = rel(this.pool, ['sessions', 'start', harness, '--background', '--tier', tier, '--', 'pool task']).trim();
  await settle(this.pool);
});

const startedHarnesses = (pool) => (fs.existsSync(pool.started) ? fs.readFileSync(pool.started, 'utf8').trim().split('\n') : []);

Then('the pool worker ran only the {string} candidate', function (harness) {
  const line = jobLine(this.pool);
  assert.match(line, /status=finished/);
  assert.match(line, new RegExp(` account=${harness}( |$)`));
  const started = startedHarnesses(this.pool);
  assert.strictEqual(started.length, 1, started.join('\n'));
  assert.ok(started[0].startsWith(`${harness} `) && started[0].includes(model(harness)), started[0]);
});

Then('the pool worker waits because {string} is below the quota floor', function (harness) {
  const line = jobLine(this.pool);
  assert.match(line, /status=queued/);
  assert.ok(line.includes(`all ${harness} accounts below min_remaining=0.20`), line);
});

Then('no harness was started for the pool', function () {
  assert.deepStrictEqual(startedHarnesses(this.pool), []);
});

Then('starting a {string} session on pool tier {string} is refused', function (harness, tier) {
  const result = run(this.pool, ['sessions', 'start', harness, '--background', '--tier', tier, '--', 'pool task']);
  assert.notStrictEqual(result.status, 0, result.stdout);
  assert.match(result.stdout + result.stderr, /no candidate with harness/);
  assert.strictEqual(rel(this.pool, ['job', 'list']).includes('status='), false);
});

const tierRecord = (pool, name) => rel(pool, ['fleet', '--jsonl']).trim().split('\n').map((line) => JSON.parse(line))
  .find((record) => record.type === 'tier' && record.name === name);

Then('the pool fleet output lists candidates {string} then {string} for tier {string}', function (first, second, tier) {
  const text = rel(this.pool, ['fleet']);
  assert.ok(text.includes(`  ${tier} candidates=2`), text);
  [first, second].forEach((harness, index) => {
    const line = `    candidate ${index + 1} harness=${harness} model=${model(harness)} effort=medium capability=${harness}`;
    assert.ok(text.includes(line), text);
  });
  const record = tierRecord(this.pool, tier);
  assert.deepStrictEqual(record.candidates.map((entry) => entry.harness), [first, second], JSON.stringify(record));
});

Then('the pool fleet output shows the single-candidate tier {string} on {string}', function (tier, harness) {
  const text = rel(this.pool, ['fleet']);
  assert.ok(text.includes(`  ${tier} harness=${harness} model=${model(harness)} effort=low capability=${harness}\n    meter account=${harness} `), text);
  const record = tierRecord(this.pool, tier);
  assert.strictEqual(record.harness, harness);
  assert.strictEqual(record.model, model(harness));
  assert.strictEqual(record.candidates, undefined);
});
