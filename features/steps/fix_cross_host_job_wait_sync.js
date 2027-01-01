const { Given, When, Then, After, BeforeAll, AfterAll } = require('@cucumber/cucumber');
const assert = require('assert');
const fs = require('fs');
const os = require('os');
const path = require('path');
const { spawn, spawnSync } = require('child_process');

let buildDir;
let relBinary;

BeforeAll({ timeout: 600000 }, function () {
  buildDir = fs.mkdtempSync(path.join(os.tmpdir(), 'rel-xhost-wait-'));
  relBinary = path.join(buildDir, 'rel');
  const built = spawnSync('go', ['build', '-o', relBinary, './cmd/rel'], { encoding: 'utf8' });
  assert.strictEqual(built.status, 0, built.stderr);
});

AfterAll(function () {
  if (buildDir) fs.rmSync(buildDir, { recursive: true, force: true });
});

After(function () {
  const world = this.crossHostWaitSync;
  if (!world) return;
  if (world.serve && world.serve.exitCode === null) {
    world.serve.kill('SIGKILL');
  }
  fs.rmSync(world.root, { recursive: true, force: true, maxRetries: 10, retryDelay: 200 });
});

function runRel(env, args, timeoutMs = 20000) {
  return spawnSync(relBinary, args, { env, encoding: 'utf8', timeout: timeoutMs });
}

Given('a dispatching host configured with a remote worker host running rel serve', function () {
  const root = fs.mkdtempSync(path.join(os.tmpdir(), 'rel-xhost-case-'));
  const remoteHome = path.join(root, 'remote');
  const remoteDB = path.join(remoteHome, 'data', 'relajo.db');
  const remoteCfgDir = path.join(remoteHome, '.config', 'relajo');
  fs.mkdirSync(remoteCfgDir, { recursive: true });
  fs.writeFileSync(path.join(remoteCfgDir, 'config.toml'), `db = ${JSON.stringify(remoteDB)}\n`);

  const localHome = path.join(root, 'local');
  const localDB = path.join(localHome, 'data', 'relajo.db');
  const localCfgDir = path.join(localHome, '.config', 'relajo');
  fs.mkdirSync(localCfgDir, { recursive: true });
  fs.writeFileSync(
    path.join(localCfgDir, 'config.toml'),
    `db = ${JSON.stringify(localDB)}\n\n[hosts.worker]\nssh = "bot@worker.local"\ncapabilities = ["browser"]\n`,
  );

  const sshDir = path.join(root, 'sshbin');
  fs.mkdirSync(sshDir, { recursive: true });
  const sshScript = path.join(sshDir, 'ssh');
  fs.writeFileSync(
    sshScript,
    `#!/bin/sh\nwhile [ "$1" = "-o" ]; do shift 2; done\nshift\nHOME=${JSON.stringify(remoteHome)} exec sh -c "$*"\n`,
    { mode: 0o755 },
  );

  const envPath = `${buildDir}${path.delimiter}${sshDir}${path.delimiter}${process.env.PATH}`;
  const remoteEnv = { ...process.env, HOME: remoteHome, PATH: envPath };
  const localEnv = { ...process.env, HOME: localHome, PATH: envPath };

  const capRes = runRel(remoteEnv, ['--db', remoteDB, 'capability', 'add', 'browser', '--max', '1']);
  assert.strictEqual(capRes.status, 0, `${capRes.stdout}${capRes.stderr}`);

  const serve = spawn(relBinary, ['--db', remoteDB, 'serve', '--poll', '30ms', '--lease', '10s'], {
    env: remoteEnv,
    stdio: 'ignore',
  });

  this.crossHostWaitSync = { root, localDB, remoteDB, localEnv, remoteEnv, serve, jobID: '', waitResult: null };
});

When('I dispatch a job to the remote worker host via its capability', function () {
  const world = this.crossHostWaitSync;
  const res = runRel(world.localEnv, [
    '--db', world.localDB,
    'job', 'add',
    '--capability', 'browser',
    '--', 'sh', '-c', 'sleep 0.2; echo cross-host-ok',
  ]);
  assert.strictEqual(res.status, 0, `${res.stdout}${res.stderr}`);
  world.jobID = res.stdout.trim();
  assert.ok(world.jobID.startsWith('job-'), `got job id ${world.jobID}, want job-*`);
});

When('I run {string} on the dispatching host for that job id', function (cmd) {
  assert.strictEqual(cmd, 'rel job wait');
  const world = this.crossHostWaitSync;
  world.waitResult = runRel(world.localEnv, ['--db', world.localDB, 'job', 'wait', '--timeout', '10s', world.jobID], 15000);
});

Then('{string} exits with status 0 and reports the job finished with its remote output', function (cmd) {
  assert.strictEqual(cmd, 'rel job wait');
  const world = this.crossHostWaitSync;
  assert.strictEqual(world.waitResult.status, 0, `${world.waitResult.stdout}${world.waitResult.stderr}`);
  assert.ok(world.waitResult.stdout.includes('status=finished'), `got ${world.waitResult.stdout}, want status=finished`);
  assert.ok(world.waitResult.stdout.includes('cross-host-ok'), `got ${world.waitResult.stdout}, want cross-host-ok`);
});

Then('{string} on the dispatching host reports the job finished with its remote output', function (cmd) {
  assert.strictEqual(cmd, 'rel job list');
  const world = this.crossHostWaitSync;
  const res = runRel(world.localEnv, ['--db', world.localDB, 'job', 'list']);
  assert.strictEqual(res.status, 0, `${res.stdout}${res.stderr}`);
  assert.ok(res.stdout.includes(world.jobID), `got ${res.stdout}, want ${world.jobID}`);
  assert.ok(res.stdout.includes('status=finished'), `got ${res.stdout}, want status=finished`);
  assert.ok(res.stdout.includes('cross-host-ok'), `got ${res.stdout}, want cross-host-ok`);
});
