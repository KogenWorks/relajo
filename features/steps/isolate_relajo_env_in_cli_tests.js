const { Given, When, Then, Before } = require('@cucumber/cucumber');
const assert = require('assert');
const os = require('os');
const path = require('path');
const { spawnSync } = require('child_process');

Before(function () {
  this.isolateRelajoEnv = {};
});

function baseEnvWithoutRelajo() {
  const env = {};
  for (const [key, value] of Object.entries(process.env)) {
    if (!key.startsWith('RELAJO_')) {
      env[key] = value;
    }
  }
  return env;
}

Given('a shell environment with inherited Relajo worker variables set', function () {
  const env = baseEnvWithoutRelajo();
  env.RELAJO_ROLE = 'worker';
  env.RELAJO_SESSION = 'worker-session-id';
  env.RELAJO_ACCOUNT = 'test-account';
  env.RELAJO_DB = path.join(os.tmpdir(), 'relajo-inherited-worker.db');
  env.RELAJO_ALLOW_BYPASS = '1';
  env.RELAJO_JOB = 'job-1';
  env.RELAJO_ATTACHMENTS = path.join(os.tmpdir(), 'relajo-inherited-attachments');
  this.isolateRelajoEnv.env = env;
});

Given('a plain shell environment without any RELAJO_ variables set', function () {
  this.isolateRelajoEnv.env = baseEnvWithoutRelajo();
});

When(/^go test \.\/\.\.\. is run without unsetting RELAJO_ variables$/, { timeout: 600000 }, function () {
  this.isolateRelajoEnv.result = spawnSync('go', ['test', './...'], {
    env: this.isolateRelajoEnv.env,
    encoding: 'utf8',
    timeout: 300000,
  });
});

When(/^go test \.\/\.\.\. is run$/, { timeout: 600000 }, function () {
  this.isolateRelajoEnv.result = spawnSync('go', ['test', './...'], {
    env: this.isolateRelajoEnv.env,
    encoding: 'utf8',
    timeout: 300000,
  });
});

Then('the test suite exits 0', function () {
  const result = this.isolateRelajoEnv.result;
  assert.strictEqual(result.status, 0, `got exit ${result.status}, want 0\nstdout:\n${result.stdout}\nstderr:\n${result.stderr}`);
  const okLines = result.stdout.split('\n').filter((line) => line.startsWith('ok\t') || line.startsWith('ok '));
  assert.ok(okLines.length >= 2, `got ${okLines.length} passing packages, want at least 2\nstdout:\n${result.stdout}`);
});
