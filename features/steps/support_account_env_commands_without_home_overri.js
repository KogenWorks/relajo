const { Given, When, Then, After, BeforeAll, AfterAll } = require('@cucumber/cucumber');
const assert = require('assert');
const fs = require('fs');
const os = require('os');
const path = require('path');
const { spawn, spawnSync } = require('child_process');

let buildDir;
let relBinary;

BeforeAll({ timeout: 600000 }, function () {
  buildDir = fs.mkdtempSync(path.join(os.tmpdir(), 'rel-accountenv-bin-'));
  relBinary = path.join(buildDir, 'rel');
  const built = spawnSync('go', ['build', '-o', relBinary, './cmd/rel'], { encoding: 'utf8' });
  assert.strictEqual(built.status, 0, built.stderr);
});

AfterAll(function () {
  fs.rmSync(buildDir, { recursive: true, force: true });
});

After(function () {
  if (this.accountEnv) {
    fs.rmSync(this.accountEnv.root, { recursive: true, force: true, maxRetries: 10, retryDelay: 200 });
  }
});

function rel(world, args) {
  return spawnSync(relBinary, args, { cwd: world.root, env: world.env, encoding: 'utf8', input: '', timeout: 30000 });
}

function ok(world, args) {
  const result = rel(world, args);
  assert.strictEqual(result.status, 0, `rel ${args.join(' ')}: ${result.stdout}${result.stderr}`);
  return result.stdout.trim();
}

function configureAccount(context, name, lines, variables = {}) {
  const root = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), 'rel-accountenv-')));
  const home = path.join(root, 'home');
  const bin = path.join(root, 'bin');
  fs.mkdirSync(path.join(home, '.config', 'relajo'), { recursive: true });
  fs.mkdirSync(bin);
  const world = {
    root,
    accountHome: path.join(root, 'account-home'),
    launched: path.join(root, 'launched-env'),
    env: { HOME: home, PATH: `${bin}:/usr/bin:/bin` },
  };
  fs.writeFileSync(path.join(bin, 'claude'), `#!/bin/sh\nenv > "${world.launched}"\n`, { mode: 0o755 });
  const table = Object.entries(variables).map(([key, value]) => `${key} = "${value}"\n`).join('');
  fs.writeFileSync(path.join(home, '.config', 'relajo', 'config.toml'), [
    `db = "${path.join(root, 'relajo.db')}"\n`,
    '[tiers.cheap]\nharness = "claude"\nmodel = "stub-claude-model"\n',
    `[accounts.${name}]\nharness = "claude"\n`,
    ...lines(world).map((line) => `${line}\n`),
    table ? `[accounts.${name}.env]\n${table}` : '',
  ].join(''));
  context.accountEnv = world;
}

const printing = (assignment) => `env_command = "echo ${assignment}"`;

Given('a claude account {string} with static variable {string} set to {string} and no home', function (name, key, value) {
  configureAccount(this, name, () => [], { [key]: value });
});

Given('a claude account {string} with an env_command printing {string} and no home', function (name, assignment) {
  configureAccount(this, name, () => [printing(assignment)]);
});

Given('a claude account {string} with a home, static variable {string} set to {string} and an env_command printing {string}', function (name, key, value, assignment) {
  configureAccount(this, name, (world) => [`home = "${world.accountHome}"`, printing(assignment)], { [key]: value });
});

Given('a claude account {string} with an env_command that prints {string} to stderr and exits {int}', function (name, message, code) {
  configureAccount(this, name, () => [`env_command = "echo ${message} >&2; exit ${code}"`]);
});

When('the account\'s queued job is run by the service', { timeout: 60000 }, async function () {
  const world = this.accountEnv;
  ok(world, ['capability', 'add', 'claude', '--max', '1']);
  world.job = ok(world, ['job', 'add', '--capability', 'claude', '--tier', 'cheap', '--cwd', world.root,
    '--', '/bin/sh', '-c', `env > "${world.launched}"`]);
  const service = spawn(relBinary, ['serve', '--poll', '50ms'], { cwd: world.root, env: world.env, stdio: ['ignore', 'ignore', 'pipe'] });
  let log = '';
  service.stderr.on('data', (chunk) => { log += chunk; });
  const exited = new Promise((resolve) => service.on('close', resolve));
  try {
    const deadline = Date.now() + 30000;
    for (;;) {
      world.line = ok(world, ['job', 'list']).split('\n').find((line) => line.startsWith(`${world.job}:`)) ?? '';
      if (/status=(finished|failed)/.test(world.line)) break;
      assert.ok(Date.now() < deadline, `job did not end: ${world.line}\n${log}`);
      await new Promise((resolve) => setTimeout(resolve, 100));
    }
  } finally {
    service.kill('SIGTERM');
    await exited;
  }
  world.log = log;
});

When('claude is started in the foreground for that account', function () {
  this.accountEnv.start = rel(this.accountEnv, ['sessions', 'start', 'claude', '--', 'say hello']);
});

function launchedVariables(world) {
  return new Map(fs.readFileSync(world.launched, 'utf8').split('\n').filter((line) => line.includes('=')).map((line) => {
    const split = line.indexOf('=');
    return [line.slice(0, split), line.slice(split + 1)];
  }));
}

Then('the account job finished', function () {
  assert.match(this.accountEnv.line, /status=finished/, this.accountEnv.log);
});

Then('the account job saw {string} as {string}', function (key, value) {
  assert.strictEqual(launchedVariables(this.accountEnv).get(key), value);
});

Then('the account job saw no {string}', function (key) {
  assert.strictEqual(launchedVariables(this.accountEnv).get(key), undefined);
});

Then('the account job saw the account home as {string}', function (key) {
  assert.strictEqual(launchedVariables(this.accountEnv).get(key), this.accountEnv.accountHome);
});

Then('the account job failed naming {string} and {string}', function (first, second) {
  assert.match(this.accountEnv.line, /status=failed/, this.accountEnv.log);
  const status = ok(this.accountEnv, ['job', 'wait', this.accountEnv.job, '--timeout', '10s']);
  assert.ok(status.includes(first) && status.includes(second), status);
});

Then('the account job was never launched', function () {
  assert.ok(!fs.existsSync(this.accountEnv.launched), 'the command ran');
});

Then('the foreground start succeeded', function () {
  const { status, stdout, stderr } = this.accountEnv.start;
  assert.strictEqual(status, 0, `${stdout}${stderr}`);
});

Then('the foreground start failed naming {string} and {string}', function (first, second) {
  const { status, stdout, stderr } = this.accountEnv.start;
  const output = `${stdout}${stderr}`;
  assert.notStrictEqual(status, 0, output);
  assert.ok(output.includes(first) && output.includes(second), output);
});
