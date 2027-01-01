const { Given, When, Then, After, BeforeAll, AfterAll } = require('@cucumber/cucumber');
const assert = require('assert');
const fs = require('fs');
const os = require('os');
const path = require('path');
const { spawnSync } = require('child_process');

let agyTimeoutBuildDir;
let agyTimeoutRelBinary;

BeforeAll({ timeout: 600000 }, function () {
  agyTimeoutBuildDir = fs.mkdtempSync(path.join(os.tmpdir(), 'rel-agy-timeout-bin-'));
  agyTimeoutRelBinary = path.join(agyTimeoutBuildDir, 'rel');
  const built = spawnSync('go', ['build', '-o', agyTimeoutRelBinary, './cmd/rel'], { encoding: 'utf8' });
  assert.strictEqual(built.status, 0, built.stderr);
});

AfterAll(function () {
  if (agyTimeoutBuildDir) fs.rmSync(agyTimeoutBuildDir, { recursive: true, force: true });
});

After(function () {
  const ctx = this.agyMeterTimeout;
  if (!ctx) return;
  if (ctx.pidFile && fs.existsSync(ctx.pidFile)) {
    const pid = Number(fs.readFileSync(ctx.pidFile, 'utf8').trim());
    if (Number.isInteger(pid) && pid > 0) {
      try {
        process.kill(pid, 'SIGKILL');
      } catch (err) {
        if (err.code !== 'ESRCH') throw err;
      }
    }
  }
  fs.rmSync(ctx.root, { recursive: true, force: true });
});

function isProcessAlive(pid) {
  try {
    process.kill(pid, 0);
    return true;
  } catch (err) {
    if (err.code === 'ESRCH') return false;
    throw err;
  }
}

Given('an agy meter timeout test account', function () {
  const root = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), 'rel-agy-timeout-')));
  const home = path.join(root, 'home');
  const bin = path.join(root, 'bin');
  const db = path.join(root, 'relajo.db');
  const pidFile = path.join(root, 'agy.pid');
  fs.mkdirSync(path.join(home, '.config', 'relajo'), { recursive: true });
  fs.mkdirSync(bin);
  fs.writeFileSync(
    path.join(home, '.config', 'relajo', 'config.toml'),
    `db = "${db}"\n\n[accounts.agy]\nharness = "agy"\n`,
  );
  this.agyMeterTimeout = {
    root,
    bin,
    db,
    pidFile,
    env: { HOME: home, PATH: `${bin}:/usr/bin:/bin` },
  };
});

Given('the fake agy usage command waits {int} seconds before reporting {int}% weekly remaining for {string}', function (delaySeconds, remainingPercent, group) {
  const ctx = this.agyMeterTimeout;
  const resetTime = new Date(Date.now() + 100 * 3600 * 1000).toISOString();
  const output = JSON.stringify({
    command: {
      data: {
        groups: [
          {
            name: group,
            buckets: [
              {
                window: 'weekly',
                remaining_fraction: remainingPercent / 100,
                reset_time: resetTime,
              },
            ],
          },
        ],
      },
    },
  });
  const script = `#!/bin/sh\nsleep ${delaySeconds}\nprintf '%s\\n' '${output}'\n`;
  fs.writeFileSync(path.join(ctx.bin, 'agy'), script, { mode: 0o755 });
});

Given('the fake agy usage command hangs indefinitely while recording its process id', function () {
  const ctx = this.agyMeterTimeout;
  const script = `#!/bin/sh\necho $$ > '${ctx.pidFile}'\nexec sleep 120\n`;
  fs.writeFileSync(path.join(ctx.bin, 'agy'), script, { mode: 0o755 });
});

When('I refresh the meter listing for the agy meter timeout account', { timeout: 60000 }, function () {
  const ctx = this.agyMeterTimeout;
  const started = Date.now();
  const result = spawnSync(agyTimeoutRelBinary, ['meter', 'list', '--refresh', '--json'], {
    cwd: ctx.root,
    env: ctx.env,
    encoding: 'utf8',
    timeout: 45000,
  });
  ctx.elapsedMs = Date.now() - started;
  ctx.result = result;
  assert.strictEqual(result.status, 0, `rel meter list --refresh --json failed: ${result.error ?? ''}${result.stdout}${result.stderr}`);
  ctx.listing = JSON.parse(result.stdout);
});

Then('the agy meter reading records {int}% weekly remaining for {string} without a killed error', function (remainingPercent, group) {
  const ctx = this.agyMeterTimeout;
  const reading = ctx.listing.readings.find((entry) => entry.account === 'agy' && entry.group === group && entry.window === 'weekly');
  assert.ok(reading, `expected agy reading for ${group}:weekly, got ${JSON.stringify(ctx.listing)}`);
  assert.ok(!reading.last_error, `expected no last_error, got ${JSON.stringify(reading)}`);
  assert.strictEqual(reading.remaining, remainingPercent / 100, `expected remaining ${remainingPercent / 100}, got ${reading.remaining}`);
});

Then('the agy meter probe fails with a killed error and the hung process is gone', function () {
  const ctx = this.agyMeterTimeout;
  const reading = ctx.listing.readings.find((entry) => entry.account === 'agy');
  assert.ok(reading, `expected agy reading entry, got ${JSON.stringify(ctx.listing)}`);
  assert.ok(reading.last_error && reading.last_error.includes('killed'), `expected killed last_error, got ${JSON.stringify(reading)}`);
  assert.ok(ctx.elapsedMs > 10000 && ctx.elapsedMs < 35000, `expected timeout after raised limit (>10s, <35s), got ${ctx.elapsedMs}ms`);
  assert.ok(fs.existsSync(ctx.pidFile), 'expected hung agy process to have written its pid file');
  const pid = Number(fs.readFileSync(ctx.pidFile, 'utf8').trim());
  assert.ok(Number.isInteger(pid) && pid > 0, `expected valid pid, got ${pid}`);
  assert.strictEqual(isProcessAlive(pid), false, `expected hung agy process ${pid} to be terminated`);
});
