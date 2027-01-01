const { Given, When, Then, After, BeforeAll, AfterAll } = require('@cucumber/cucumber');
const assert = require('assert');
const fs = require('fs');
const os = require('os');
const path = require('path');
const { spawn, spawnSync } = require('child_process');
const { DatabaseSync } = require('node:sqlite');

const hour = 3600;
const minute = 60;
const serviceDeadlineMilliseconds = 30000;

let taperBuildDir;
let taperRelBinary;

BeforeAll({ timeout: 600000 }, function () {
  taperBuildDir = fs.mkdtempSync(path.join(os.tmpdir(), 'rel-taper-bin-'));
  taperRelBinary = path.join(taperBuildDir, 'rel');
  const built = spawnSync('go', ['build', '-o', taperRelBinary, './cmd/rel'], { encoding: 'utf8' });
  assert.strictEqual(built.status, 0, built.stderr);
});

AfterAll(function () {
  if (taperBuildDir) fs.rmSync(taperBuildDir, { recursive: true, force: true });
});

After(function () {
  if (this.taperQuota) fs.rmSync(this.taperQuota.root, { recursive: true, force: true });
});

function nowSeconds() {
  return Math.floor(Date.now() / 1000);
}

function runTaperRel(ctx, args) {
  const result = spawnSync(taperRelBinary, args, {
    cwd: ctx.root,
    env: ctx.env,
    encoding: 'utf8',
    timeout: 30000,
  });
  assert.strictEqual(result.status, 0, `rel ${args.join(' ')}: ${result.error ?? ''}${result.stdout}${result.stderr}`);
  return result.stdout;
}

function createTaperAccounts(world, accounts) {
  const root = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), 'rel-taper-')));
  const home = path.join(root, 'home');
  const db = path.join(root, 'relajo.db');
  fs.mkdirSync(path.join(home, '.config', 'relajo'), { recursive: true });
  const prefer = accounts.map((a) => `"${a.name}"`).join(', ');
  const sections = accounts.map((a) => {
    const disabled = a.disabled ? 'disabled = true\n' : '';
    return `[accounts.${a.name}]\nharness = "claude"\nhome = "${path.join(root, a.name)}"\n${disabled}`;
  });
  fs.writeFileSync(path.join(home, '.config', 'relajo', 'config.toml'), [
    `db = "${db}"\nmin_remaining = 0.20\nprefer = [${prefer}]\n`,
    '[tiers.cheap]\nharness = "claude"\nmodel = "stub-claude-model"\n',
    ...sections,
  ].join(''));
  world.taperQuota = { root, db, env: { HOME: home, PATH: '/usr/bin:/bin' } };
  runTaperRel(world.taperQuota, ['capability', 'add', 'claude', '--max', '1']);
}

function seedTaperReading(ctx, account, remainingPercent, resetAt, readAt) {
  const database = new DatabaseSync(ctx.db);
  try {
    database.exec('PRAGMA busy_timeout = 10000');
    database.prepare('DELETE FROM usage_readings WHERE account = ? AND window_name = ?').run(account, 'seven_day');
    database.prepare(`INSERT INTO usage_readings (account, harness, window_name, remaining_fraction, reset_at, read_at)
      VALUES (?, 'claude', 'seven_day', ?, ?, ?)`).run(account, remainingPercent / 100, resetAt, readAt);
  } finally {
    database.close();
  }
}

function taperJobLine(ctx, id) {
  return runTaperRel(ctx, ['job', 'list']).split('\n').find((line) => line.startsWith(`${id}:`)) ?? '';
}

async function serveTaperUntilSettled(ctx) {
  const service = spawn(taperRelBinary, ['serve', '--poll', '50ms'], {
    cwd: ctx.root,
    env: ctx.env,
    stdio: ['ignore', 'ignore', 'pipe'],
  });
  let log = '';
  service.stderr.on('data', (chunk) => { log += chunk; });
  const exited = new Promise((resolve) => service.on('close', resolve));
  try {
    const deadline = Date.now() + serviceDeadlineMilliseconds;
    while (true) {
      const line = taperJobLine(ctx, ctx.job);
      if (/status=(finished|failed)/.test(line) || /status=queued .*reason=/.test(line)) {
        break;
      }
      assert.ok(Date.now() < deadline, `job ${ctx.job} did not settle: ${line}\n${log}`);
      await new Promise((resolve) => setTimeout(resolve, 100));
    }
  } finally {
    service.kill('SIGTERM');
    await exited;
  }
}

Given('a single tapered-quota claude account {string}', function (name) {
  createTaperAccounts(this, [{ name, disabled: false }]);
});

Given('tapered-quota claude accounts {string} \\(disabled) and {string} \\(enabled)', function (first, second) {
  createTaperAccounts(this, [{ name: first, disabled: true }, { name: second, disabled: false }]);
});

Given('tapered-quota claude accounts {string} \\(enabled) and {string} \\(enabled)', function (first, second) {
  createTaperAccounts(this, [{ name: first, disabled: false }, { name: second, disabled: false }]);
});

Given('tapered-quota reading for {string} has {float}% weekly remaining, resetting in {float} hours, read {int} minutes ago', function (account, remaining, hours, ageMinutes) {
  const now = nowSeconds();
  seedTaperReading(this.taperQuota, account, remaining, Math.round(now + hours * hour), now - ageMinutes * minute);
});

Given('tapered-quota reading for {string} has {float}% weekly remaining, expired {int} minute ago, read {int} minutes ago', function (account, remaining, expiredMinutes, ageMinutes) {
  const now = nowSeconds();
  seedTaperReading(this.taperQuota, account, remaining, now - expiredMinutes * minute, now - ageMinutes * minute);
});

Given('tapered-quota reading for {string} has {float}% weekly remaining, with no reset set, read {int} minutes ago', function (account, remaining, ageMinutes) {
  const now = nowSeconds();
  seedTaperReading(this.taperQuota, account, remaining, 0, now - ageMinutes * minute);
});

When('a tapered-quota claude job is dispatched by the service', { timeout: 60000 }, async function () {
  const ctx = this.taperQuota;
  ctx.job = runTaperRel(ctx, ['job', 'add', '--capability', 'claude', '--tier', 'cheap', '--cwd', ctx.root, '--', '/bin/sh', '-c', 'true']).trim();
  await serveTaperUntilSettled(ctx);
});

Then('the tapered-quota job is finished on {string}', function (account) {
  const line = taperJobLine(this.taperQuota, this.taperQuota.job);
  assert.match(line, /status=finished/, line);
  assert.match(line, new RegExp(` account=${account}( |$)`), line);
});

Then('the tapered-quota job is queued', function () {
  const line = taperJobLine(this.taperQuota, this.taperQuota.job);
  assert.match(line, /status=queued/, line);
});
