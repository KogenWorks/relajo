const { Given, When, Then, After } = require('@cucumber/cucumber');
const assert = require('assert');
const fs = require('fs');
const os = require('os');
const path = require('path');
const { spawnSync } = require('child_process');

After(function () {
  if (this.untargetedStatus) fs.rmSync(this.untargetedStatus.root, { recursive: true, force: true });
});

function run(world, command, args, input = '') {
  const result = spawnSync(command, args, { cwd: world.root, env: world.env, encoding: 'utf8', input, timeout: 60000 });
  assert.strictEqual(result.status, 0, `${command} ${args.join(' ')}: got status ${result.status} ${result.error ?? ''}${result.stdout}${result.stderr}, want 0`);
  return result.stdout.trim();
}

function storeRemote(db, id) {
  const script = [
    'import sqlite3, sys',
    'conn = sqlite3.connect(sys.argv[1], timeout=5)',
    'conn.execute("UPDATE jobs SET host = ?, status = ? WHERE id = ?", ("farbox", "running", sys.argv[2]))',
    'conn.commit()',
  ].join('\n');
  const result = spawnSync('python3', ['-c', script, db, id], { encoding: 'utf8' });
  assert.strictEqual(result.status, 0, `got ${result.error ?? ''}${result.stderr}, want the job stored as remote`);
}

Given('skip-remote-poll-in-untargeted-status: remote jobs {string} and {string} stored as running that their host now reports as finished', { timeout: 110000 }, function (first, second) {
  const root = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), 'rel-untargeted-')));
  const home = path.join(root, 'home');
  const bin = path.join(root, 'bin');
  const db = path.join(root, 'relajo.db');
  const world = {
    root,
    rel: path.join(bin, 'rel'),
    marker: path.join(root, 'ssh.ran'),
    env: { HOME: home, PATH: `${bin}:/usr/bin:/bin` },
    jobs: {},
  };
  this.untargetedStatus = world;
  fs.mkdirSync(path.join(home, '.config', 'relajo'), { recursive: true });
  fs.mkdirSync(bin);
  fs.writeFileSync(path.join(home, '.config', 'relajo', 'config.toml'), `db = "${db}"\n[hosts.farbox]\nssh = "bot@farbox"\n`);
  const built = spawnSync('go', ['build', '-o', world.rel, './cmd/rel'], { encoding: 'utf8', timeout: 100000 });
  assert.strictEqual(built.status, 0, `got ${built.error ?? ''}${built.stderr}, want a built rel`);
  run(world, world.rel, ['capability', 'add', 'default', '--max', '2']);
  const reports = [first, second].map((name) => {
    const id = run(world, world.rel, ['job', 'add', '--capability', 'default', '--cwd', root, '--', 'true']);
    storeRemote(db, id);
    world.jobs[name] = id;
    return JSON.stringify({ path: id, level: 'note', message: 'status=finished exit_code=0' });
  });
  const replies = path.join(root, 'replies.jsonl');
  fs.writeFileSync(replies, `${reports.join('\n')}\n`);
  fs.writeFileSync(path.join(bin, 'ssh'), `#!/bin/sh\ntouch '${world.marker}'\ncat '${replies}'\n`, { mode: 0o755 });
});

function callStatus(world, args) {
  fs.rmSync(world.marker, { force: true });
  const call = { jsonrpc: '2.0', id: 1, method: 'tools/call', params: { name: 'relajo_status', arguments: args } };
  const reply = JSON.parse(run(world, world.rel, ['mcp'], `${JSON.stringify(call)}\n`));
  assert.ok(reply.result && !reply.result.isError, `got ${JSON.stringify(reply)}, want a successful reply`);
  world.text = reply.result.content[0].text;
}

When('skip-remote-poll-in-untargeted-status: an agent calls relajo_status without a target', { timeout: 90000 }, function () {
  callStatus(this.untargetedStatus, {});
});

When('skip-remote-poll-in-untargeted-status: an agent calls relajo_status with the id of job {string}', { timeout: 90000 }, function (name) {
  callStatus(this.untargetedStatus, { id: this.untargetedStatus.jobs[name] });
});

When('skip-remote-poll-in-untargeted-status: an agent calls relajo_status with ids holding job {string}', { timeout: 90000 }, function (name) {
  callStatus(this.untargetedStatus, { ids: [this.untargetedStatus.jobs[name]] });
});

Then('skip-remote-poll-in-untargeted-status: the call did not use SSH', function () {
  assert.strictEqual(fs.existsSync(this.untargetedStatus.marker), false, 'got an ssh invocation, want none');
});

Then('skip-remote-poll-in-untargeted-status: the call used SSH', function () {
  assert.strictEqual(fs.existsSync(this.untargetedStatus.marker), true, 'got no ssh invocation, want one');
});

Then('skip-remote-poll-in-untargeted-status: the reply shows job {string} as {string}', function (name, status) {
  const { text, jobs } = this.untargetedStatus;
  const line = text.split('\n').find((candidate) => candidate.startsWith(`job=${jobs[name]} `));
  assert.ok(line && line.includes(`status=${status}`) && line.includes('host=farbox'), `got ${text}, want job ${name} status=${status} host=farbox`);
});
