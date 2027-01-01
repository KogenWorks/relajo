const { Given, When, Then, After } = require('@cucumber/cucumber');
const assert = require('assert');
const fs = require('fs');
const os = require('os');
const path = require('path');
const { spawn, spawnSync } = require('child_process');

function createWorld(scenario) {
  const root = fs.mkdtempSync(path.join(os.tmpdir(), 'rel-poll-newest-'));
  const binDir = path.join(root, 'bin');
  fs.mkdirSync(binDir);
  const relBinary = path.join(binDir, 'rel');
  const built = spawnSync('go', ['build', '-o', relBinary, './cmd/rel'], { encoding: 'utf8' });
  assert.strictEqual(built.status, 0, built.stderr);
  scenario.pollNewestFirst = { root, binDir, relBinary };
  return scenario.pollNewestFirst;
}

function createHome(world, name, extraConfig) {
  const home = path.join(world.root, name);
  const db = path.join(home, 'data', 'relajo.db');
  const configDir = path.join(home, '.config', 'relajo');
  fs.mkdirSync(configDir, { recursive: true });
  fs.writeFileSync(path.join(configDir, 'config.toml'), `db = ${JSON.stringify(db)}\n${extraConfig}`);
  const env = { ...process.env, HOME: home, PATH: `${world.binDir}${path.delimiter}${process.env.PATH}` };
  return { db, env };
}

function rel(world, machine, args) {
  const res = spawnSync(world.relBinary, ['--db', machine.db, ...args], { env: machine.env, encoding: 'utf8', timeout: 30000 });
  assert.strictEqual(res.status, 0, `rel ${args.join(' ')}: got status ${res.status}\n${res.stdout}${res.stderr}`);
  return res.stdout;
}

After(function () {
  const world = this.pollNewestFirst;
  if (!world) return;
  if (world.serve && world.serve.exitCode === null) world.serve.kill('SIGKILL');
  fs.rmSync(world.root, { recursive: true, force: true, maxRetries: 10, retryDelay: 200 });
});

Given('a remote worker host with {int} older finished jobs', { timeout: 300000 }, function (count) {
  const world = createWorld(this);
  world.remote = createHome(world, 'remote', '');
  world.local = createHome(world, 'local', '\n[hosts.worker]\nssh = "bot@worker.local"\ncapabilities = ["browser"]\n');
  fs.writeFileSync(
    path.join(world.binDir, 'ssh'),
    `#!/bin/sh\nwhile [ "$1" = "-o" ]; do shift 2; done\nshift\nHOME=${JSON.stringify(world.remote.env.HOME)} exec sh -c "$*"\n`,
    { mode: 0o755 },
  );
  rel(world, world.remote, ['capability', 'add', 'browser', '--max', '8']);
  const ids = [];
  for (let i = 0; i < count; i++) {
    ids.push(rel(world, world.remote, ['job', 'add', '--capability', 'browser', '--', 'true']).trim());
  }
  world.serve = spawn(world.relBinary, ['--db', world.remote.db, 'serve', '--poll', '30ms', '--lease', '10s'], {
    env: world.remote.env,
    stdio: 'ignore',
  });
  const waited = rel(world, world.remote, ['job', 'wait', '--timeout', '25s', ...ids]);
  assert.strictEqual(waited.match(/status=finished/g)?.length, count, `got ${waited}, want ${count} finished jobs`);
});

When('I dispatch a new job to that remote host and run rel job wait for it', { timeout: 60000 }, function () {
  const world = this.pollNewestFirst;
  world.jobID = rel(world, world.local, ['job', 'add', '--capability', 'browser', '--', 'sh', '-c', 'echo newest-remote-output']).trim();
  world.waited = spawnSync(world.relBinary, ['--db', world.local.db, 'job', 'wait', '--timeout', '10s', world.jobID], {
    env: world.local.env,
    encoding: 'utf8',
    timeout: 30000,
  });
});

Then('the wait exits 0 and reports the new remote job finished with its output', function () {
  const { waited, jobID } = this.pollNewestFirst;
  const output = `${waited.stdout}${waited.stderr}`;
  assert.strictEqual(waited.status, 0, `got status ${waited.status}, want 0: ${output}`);
  assert.ok(output.includes(jobID), `got ${output}, want ${jobID}`);
  assert.ok(output.includes('status=finished'), `got ${output}, want status=finished`);
  assert.ok(output.includes('newest-remote-output'), `got ${output}, want newest-remote-output`);
});

Given('a job store holding {int} jobs added one after another', { timeout: 300000 }, function (count) {
  const world = createWorld(this);
  world.local = createHome(world, 'local', '');
  rel(world, world.local, ['capability', 'add', 'browser', '--max', '1']);
  world.ids = [];
  for (let i = 0; i < count; i++) {
    world.ids.push(rel(world, world.local, ['job', 'add', '--capability', 'browser', '--', 'true']).trim());
  }
});

When('I run the bounded rel job list', function () {
  const world = this.pollNewestFirst;
  world.listed = rel(world, world.local, ['job', 'list', '--json']);
});

Then('it shows the {int} newest jobs with the newest first', function (limit) {
  const { listed, ids } = this.pollNewestFirst;
  assert.deepStrictEqual(JSON.parse(listed).map((job) => job.id), ids.slice(-limit).reverse());
});
