const { Given, When, Then, After } = require('@cucumber/cucumber');
const assert = require('assert');
const fs = require('fs');
const os = require('os');
const path = require('path');
const { spawn, spawnSync } = require('child_process');
const { setTimeout: sleep } = require('timers/promises');

function rel(world, machine, args, timeout = 60000) {
  return spawnSync(world.bin, ['--db', machine.db, ...args], { cwd: world.root, env: machine.env, encoding: 'utf8', timeout });
}

function relOk(world, machine, args, input) {
  const result = rel(world, machine, args, input);
  assert.strictEqual(result.status, 0, `rel ${args.join(' ')}: got status ${result.status} ${result.error ?? ''}${result.stdout}${result.stderr}, want 0`);
  return result.stdout;
}

function machine(world, name, extraConfig) {
  const home = path.join(world.root, name);
  const db = path.join(home, 'relajo.db');
  fs.mkdirSync(path.join(home, '.config', 'relajo'), { recursive: true });
  fs.writeFileSync(path.join(home, '.config', 'relajo', 'config.toml'), `db = ${JSON.stringify(db)}\n${extraConfig}`);
  return { db, env: { HOME: home, PATH: `${world.binDir}:/usr/bin:/bin` } };
}

function serve(world, target) {
  world.services.push(spawn(world.bin, ['--db', target.db, 'serve', '--poll', '30ms'], { cwd: world.root, env: target.env, stdio: 'ignore' }));
}

function storedLine(world) {
  const call = { jsonrpc: '2.0', id: 1, method: 'tools/call', params: { name: 'relajo_status', arguments: {} } };
  const result = spawnSync(world.bin, ['--db', world.local.db, 'mcp'], { cwd: world.root, env: world.local.env, encoding: 'utf8', input: `${JSON.stringify(call)}\n`, timeout: 30000 });
  assert.strictEqual(result.status, 0, `got ${result.stderr}, want relajo_status to answer`);
  const text = JSON.parse(result.stdout.trim()).result.content[0].text;
  return text.split('\n').find((line) => line.startsWith(`job=${world.jobID} `)) ?? '';
}

async function until(read, accept, limit, wanted) {
  const deadline = Date.now() + limit;
  let seen = read();
  while (!accept(seen)) {
    assert.ok(Date.now() < deadline, `got ${seen}, want ${wanted}`);
    await sleep(250);
    seen = read();
  }
  return seen;
}

After({ timeout: 60000 }, async function () {
  const world = this.reconcileRemoteRunning;
  if (!world) return;
  fs.writeFileSync(world.release, '');
  for (const service of world.services) {
    if (service.exitCode === null && service.signalCode === null) {
      const exited = new Promise((resolve) => service.once('exit', resolve));
      service.kill('SIGTERM');
      await exited;
    }
  }
  fs.rmSync(world.root, { recursive: true, force: true, maxRetries: 10, retryDelay: 200 });
});

Given('reconcile-remote-running: a coordinator whose remote host is running one of its jobs', { timeout: 300000 }, async function () {
  const root = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), 'rel-reconcile-')));
  const binDir = path.join(root, 'bin');
  fs.mkdirSync(binDir);
  const world = { root, binDir, bin: path.join(binDir, 'rel'), down: path.join(root, 'host.down'), release: path.join(root, 'release'), services: [] };
  this.reconcileRemoteRunning = world;
  const built = spawnSync('go', ['build', '-o', world.bin, './cmd/rel'], { encoding: 'utf8', timeout: 280000 });
  assert.strictEqual(built.status, 0, `got ${built.error ?? ''}${built.stderr}, want a built rel`);
  world.remote = machine(world, 'remote', '');
  world.local = machine(world, 'local', '\n[hosts.worker]\nssh = "bot@worker.invalid"\ncapabilities = ["browser"]\n');
  fs.writeFileSync(
    path.join(binDir, 'ssh'),
    `#!/bin/sh\nif [ -e '${world.down}' ]; then echo 'ssh: connect to host worker.invalid port 22: Connection refused' >&2; exit 255; fi\nwhile [ "$1" = "-o" ]; do shift 2; done\nshift\nHOME='${world.remote.env.HOME}' exec sh -c "$*"\n`,
    { mode: 0o755 },
  );
  relOk(world, world.remote, ['capability', 'add', 'browser', '--max', '1']);
  serve(world, world.remote);
  world.jobID = relOk(world, world.local, ['job', 'add', '--capability', 'browser', '--', 'sh', '-c', `while [ ! -e '${world.release}' ]; do sleep 0.1; done; echo recovered-output`]).trim();
  await until(() => relOk(world, world.local, ['job', 'list']), (text) => text.includes('status=running'), 30000, 'status=running on the coordinator');
});

Given('reconcile-remote-running: the remote host stops answering over SSH', function () {
  fs.writeFileSync(this.reconcileRemoteRunning.down, '');
});

Then('reconcile-remote-running: rel job list shows the job as unreachable', function () {
  const world = this.reconcileRemoteRunning;
  const listed = relOk(world, world.local, ['job', 'list']);
  const line = listed.split('\n').find((candidate) => candidate.includes(world.jobID) && candidate.includes('status='));
  assert.ok(line && line.includes('status=unreachable'), `got ${listed}, want ${world.jobID} status=unreachable`);
});

Then('reconcile-remote-running: rel job wait returns without waiting for its timeout and reports the job unreachable', { timeout: 60000 }, function () {
  const world = this.reconcileRemoteRunning;
  const waited = rel(world, world.local, ['job', 'wait', '--timeout', '40s', world.jobID], 20000);
  const output = `${waited.error ?? ''}${waited.stdout}${waited.stderr}`;
  assert.ok(!waited.error, `got ${output}, want wait to return before its timeout`);
  assert.notStrictEqual(waited.status, 0, `got status 0 with ${output}, want non-zero`);
  assert.ok(output.includes(`job=${world.jobID} status=unreachable`), `got ${output}, want the job unreachable`);
  assert.ok(!output.includes('timed out'), `got ${output}, want no timeout`);
});

Given('reconcile-remote-running: the coordinator runs rel serve', function () {
  const world = this.reconcileRemoteRunning;
  serve(world, world.local);
});

Given('reconcile-remote-running: the stored status becomes unreachable', { timeout: 60000 }, async function () {
  const world = this.reconcileRemoteRunning;
  await until(() => storedLine(world), (line) => line.includes('status=unreachable'), 30000, 'status=unreachable');
});

When('reconcile-remote-running: the job ends on the remote host and the host answers again', { timeout: 60000 }, function () {
  const world = this.reconcileRemoteRunning;
  fs.writeFileSync(world.release, '');
  relOk(world, world.remote, ['job', 'wait', '--timeout', '30s', world.jobID]);
  fs.rmSync(world.down);
});

Then('reconcile-remote-running: the stored status becomes finished with the remote output', { timeout: 120000 }, async function () {
  const world = this.reconcileRemoteRunning;
  const line = await until(() => storedLine(world), (seen) => seen.includes('status=finished'), 100000, 'status=finished');
  assert.ok(line.includes('recovered-output'), `got ${line}, want recovered-output`);
});
