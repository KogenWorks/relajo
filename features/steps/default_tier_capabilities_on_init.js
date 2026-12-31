const { Given, When, Then, Before, After, BeforeAll, AfterAll } = require('@cucumber/cucumber');
const assert = require('assert');
const fs = require('fs');
const os = require('os');
const path = require('path');
const { spawnSync } = require('child_process');

let buildDir;
let relBinary;

BeforeAll({ timeout: 600000 }, function () {
  buildDir = fs.mkdtempSync(path.join(os.tmpdir(), 'rel-tier-defaults-bin-'));
  relBinary = path.join(buildDir, 'rel');
  const built = spawnSync('go', ['build', '-o', relBinary, './cmd/rel'], { encoding: 'utf8' });
  assert.strictEqual(built.status, 0, built.stderr);
});

AfterAll(function () {
  fs.rmSync(buildDir, { recursive: true, force: true });
});

Before(function () {
  this.tierDefaults = {};
});

After(function () {
  if (this.tierDefaults.root) {
    fs.rmSync(this.tierDefaults.root, { recursive: true, force: true, maxRetries: 10, retryDelay: 200 });
  }
});

function stubHarness(world, body) {
  fs.writeFileSync(path.join(world.bin, 'claude'), `#!/bin/sh\n${body}\n`, { mode: 0o755 });
}

function rel(world, args, input = '') {
  const result = spawnSync(relBinary, args, { cwd: world.work, env: world.env, encoding: 'utf8', input, timeout: 60000 });
  assert.strictEqual(result.status, 0, `${result.stdout}${result.stderr}`);
  return result.stdout;
}

function spawnWorker(world, task) {
  const request = { jsonrpc: '2.0', id: 1, method: 'tools/call', params: { name: 'relajo_spawn', arguments: { task } } };
  const reply = JSON.parse(rel(world, ['mcp'], `${JSON.stringify(request)}\n`).trim()).result;
  assert.ok(!reply.isError, reply.content[0].text);
  return reply.content[0].text.split('\n')[0];
}

async function finished(world, jobId) {
  for (;;) {
    const line = rel(world, ['job', 'list']).split('\n').find((entry) => entry.startsWith(`${jobId}:`));
    if (line && /status=(finished|failed)/.test(line)) return line;
    await new Promise((resolve) => setTimeout(resolve, 100));
  }
}

Given('a fresh machine whose cheap tier omits its capability', function () {
  const world = this.tierDefaults;
  world.root = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), 'rel-tier-defaults-')));
  for (const name of ['home', 'work', 'bin']) {
    world[name] = path.join(world.root, name);
    fs.mkdirSync(world[name]);
  }
  stubHarness(world, `echo '{"type":"result","result":"stub-worker-answer"}'`);
  world.env = { HOME: world.home, PATH: `${world.bin}:/usr/bin:/bin` };
  const directory = path.join(world.home, '.config', 'relajo');
  fs.mkdirSync(directory, { recursive: true });
  fs.writeFileSync(path.join(directory, 'config.toml'),
    `db = "${path.join(world.root, 'relajo.db')}"\n[tiers.cheap]\nharness = "claude"\nmodel = "stub-model"\n`);
});

Given('the defaults user limits the {string} capability to {int}', function (name, limit) {
  rel(this.tierDefaults, ['capability', 'add', name, '--max', String(limit)]);
});

When('the defaults user runs initial setup', function () {
  const world = this.tierDefaults;
  world.setup = rel(world, ['init', '--no-service']);
});

Then('setup reports a registered {string} capability', function (name) {
  const { setup } = this.tierDefaults;
  assert.ok(new RegExp(`capability:${name}\\b.*max=[1-9]`).test(setup), setup);
});

Then('setup reports the {string} capability limited to {int}', function (name, limit) {
  const { setup } = this.tierDefaults;
  assert.ok(new RegExp(`capability:${name}\\b.*max=${limit}\\b`).test(setup), setup);
});

When('the defaults user spawns a default-tier worker', function () {
  this.tierDefaults.jobs = [spawnWorker(this.tierDefaults, 'do the work')];
});

Then('the stub harness runs the job under the {string} capability', { timeout: 30000 }, async function (name) {
  const line = await finished(this.tierDefaults, this.tierDefaults.jobs[0]);
  for (const wanted of ['status=finished', `capability=${name} `, 'stub-worker-answer']) assert.ok(line.includes(wanted), line);
});

When('the defaults user spawns two slow default-tier workers', function () {
  const world = this.tierDefaults;
  const running = path.join(world.root, 'running');
  world.overlap = path.join(world.root, 'overlap');
  stubHarness(world, `mkdir "${running}" 2>/dev/null || touch "${world.overlap}"\nsleep 2\nrmdir "${running}" 2>/dev/null\necho '{"type":"result","result":"stub-worker-answer"}'`);
  world.jobs = [spawnWorker(world, 'first'), spawnWorker(world, 'second')];
});

Then('both workers finish without ever running at the same time', { timeout: 60000 }, async function () {
  const world = this.tierDefaults;
  for (const jobId of world.jobs) {
    const line = await finished(world, jobId);
    assert.ok(line.includes('status=finished'), line);
  }
  assert.ok(!fs.existsSync(world.overlap), 'the workers overlapped, so the custom limit was lost');
});
