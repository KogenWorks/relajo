const { Given, When, Then, Before, After, BeforeAll, AfterAll } = require('@cucumber/cucumber');
const assert = require('assert');
const crypto = require('crypto');
const fs = require('fs');
const os = require('os');
const path = require('path');
const { spawn, spawnSync } = require('child_process');

let buildDir;
let relBinary;

BeforeAll({ timeout: 600000 }, function () {
  buildDir = fs.mkdtempSync(path.join(os.tmpdir(), 'rel-cross-bin-'));
  relBinary = path.join(buildDir, 'rel');
  const built = spawnSync('go', ['build', '-o', relBinary, './cmd/rel'], { encoding: 'utf8' });
  assert.strictEqual(built.status, 0, built.stderr);
});

AfterAll(function () {
  fs.rmSync(buildDir, { recursive: true, force: true });
});

Before({ tags: '@cross-host' }, function () {
  const root = fs.mkdtempSync(path.join(os.tmpdir(), 'rel-cross-'));
  this.crossHost = { root, servers: [] };
});

After({ tags: '@cross-host' }, async function () {
  for (const server of this.crossHost.servers) {
    if (server.exitCode !== null || server.signalCode !== null) continue;
    const exited = new Promise((resolve) => server.once('exit', resolve));
    server.kill('SIGTERM');
    await exited;
  }
  fs.rmSync(this.crossHost.root, { recursive: true, force: true, maxRetries: 10, retryDelay: 100 });
});

function script(file, body) {
  fs.writeFileSync(file, `#!/bin/sh\n${body}\n`, { mode: 0o755 });
}

function machine(root, name, config) {
  const home = path.join(root, name, 'home');
  const bin = path.join(root, name, 'bin');
  const work = path.join(root, name, 'work');
  const harnessLog = path.join(root, name, 'claude.log');
  for (const dir of [path.join(home, '.config', 'relajo'), bin, work]) fs.mkdirSync(dir, { recursive: true });
  fs.writeFileSync(path.join(home, '.config', 'relajo', 'config.toml'), `db = "${path.join(root, name, 'relajo.db')}"\n${config}`);
  fs.symlinkSync(relBinary, path.join(bin, 'rel'));
  script(path.join(bin, 'claude'), `printf '%s\\n' "$*" >> "${harnessLog}"`);
  const env = Object.fromEntries(Object.entries(process.env).filter(([key]) => !key.startsWith('RELAJO_')));
  env.HOME = home;
  env.PATH = bin + path.delimiter + process.env.PATH;
  return { home, bin, work, env, harnessLog };
}

function rel(on, args, input = '') {
  const result = spawnSync(relBinary, args, { cwd: on.work, env: on.env, encoding: 'utf8', input, timeout: 30000 });
  assert.strictEqual(result.status, 0, `rel ${args.join(' ')}: ${result.stdout}${result.stderr}`);
  return result.stdout.trim();
}

function serve(world, on) {
  world.servers.push(spawn(relBinary, ['serve', '--poll', '50ms'], { cwd: on.work, env: on.env, stdio: 'ignore' }));
}

async function until(check, what) {
  const deadline = Date.now() + 20000;
  while (!check()) {
    assert.ok(Date.now() < deadline, `timed out waiting for ${what()}`);
    await new Promise((resolve) => setTimeout(resolve, 50));
  }
}

function read(file) {
  return fs.existsSync(file) ? fs.readFileSync(file, 'utf8') : '';
}

function addSession(on, id) {
  const transcript = path.join(on.work, 'session.jsonl');
  const line = { type: 'user', timestamp: new Date(Date.now() - 10 * 60 * 1000).toISOString(), message: { content: 'fix the bug' } };
  fs.writeFileSync(transcript, JSON.stringify(line) + '\n');
  rel(on, ['sessions', 'add', transcript, '--harness', 'claude', '--id', id]);
}

function sendWithAttachment(world) {
  world.bytes = crypto.randomBytes(256);
  const attachment = path.join(world.local.work, 'shot.png');
  fs.writeFileSync(attachment, world.bytes);
  world.messageId = rel(world.local, ['message', 'send', world.sessionId, 'look at the shot', '--attach', attachment, '--wake']);
}

function filesNamed(dir, name) {
  return fs.readdirSync(dir, { recursive: true })
    .filter((entry) => path.basename(entry) === name)
    .map((entry) => path.join(dir, entry));
}

Given('a local machine that configures the alias {string} for a remote machine whose hostname is {string}', function (alias, hostname) {
  const world = this.crossHost;
  world.sshLog = path.join(world.root, 'ssh.log');
  world.local = machine(world.root, 'local', `[hosts.${alias}]\nssh = "bot@${alias}"\ncapabilities = ["browser"]\n`);
  world.remote = machine(world.root, 'remote', '');
  world.remoteHostname = hostname;
  script(path.join(world.remote.bin, 'hostname'), `echo ${hostname}`);
  script(path.join(world.local.bin, 'ssh'), [
    `printf '%s\\n' "$*" >> "${world.sshLog}"`,
    `[ "$1" = "bot@${alias}" ] || exit 255`,
    'shift',
    `cd "${world.remote.work}" && HOME="${world.remote.home}" PATH="${world.remote.env.PATH}" exec sh -c "$*"`,
  ].join('\n'));
});

Given('a claude session on the remote machine that the local machine knows by its remote hostname', function () {
  const world = this.crossHost;
  world.sessionId = crypto.randomUUID();
  addSession(world.remote, world.sessionId);
  const rows = JSON.parse(rel(world.remote, ['sessions', 'export']));
  for (const row of rows) row.host = world.remoteHostname;
  rel(world.local, ['sessions', 'import'], JSON.stringify(rows));
});

Given('a claude session on the local machine', function () {
  const world = this.crossHost;
  world.sessionId = crypto.randomUUID();
  addSession(world.local, world.sessionId);
});

Given('the remote machine serves the capability {string} and the local machine serves jobs too', function (capability) {
  const world = this.crossHost;
  rel(world.remote, ['capability', 'add', capability, '--max', '1']);
  serve(world, world.remote);
});

Given('the local machine serves its own capability {string}', function (capability) {
  const world = this.crossHost;
  rel(world.local, ['capability', 'add', capability, '--max', '1']);
  serve(world, world.local);
});

When('I send that session a message with an attached file and the wake flag from the local machine', function () {
  sendWithAttachment(this.crossHost);
});

When('I send that local session a message with an attached file and the wake flag', function () {
  sendWithAttachment(this.crossHost);
});

When('I queue a job needing {string} on the local machine', function (capability) {
  const world = this.crossHost;
  world.marker = path.join(world.root, 'ran-on');
  world.jobId = rel(world.local, ['job', 'add', '--capability', capability, '--', 'sh', '-c', `printf '%s\\n' "$HOME" >> "${world.marker}"`]);
});

Then('the remote inbox lists that message as delivered', function () {
  const world = this.crossHost;
  const inbox = rel(world.remote, ['message', 'list', '--session', world.sessionId]);
  assert.ok(inbox.includes(world.messageId) && inbox.includes('status=delivered') && inbox.includes('look at the shot'), `got remote inbox ${JSON.stringify(inbox)}, want ${world.messageId} delivered`);
});

Then('the attached file is on the remote machine with the same bytes', function () {
  const world = this.crossHost;
  const found = filesNamed(path.join(world.root, 'remote'), 'shot.png');
  assert.strictEqual(found.length, 1, `got remote files ${JSON.stringify(found)}, want one shot.png`);
  assert.deepStrictEqual(fs.readFileSync(found[0]), world.bytes);
});

Then('the remote session was resumed with the message', function () {
  const world = this.crossHost;
  const calls = read(world.remote.harnessLog);
  assert.ok(calls.includes(`--resume ${world.sessionId} look at the shot`), `got remote claude calls ${JSON.stringify(calls)}, want a resume`);
});

Then('the local session was resumed with the message', function () {
  const world = this.crossHost;
  const calls = read(world.local.harnessLog);
  assert.ok(calls.includes(`--resume ${world.sessionId} look at the shot`), `got local claude calls ${JSON.stringify(calls)}, want a resume`);
});

Then('no harness ran on the local machine', function () {
  assert.strictEqual(read(this.crossHost.local.harnessLog), '');
});

Then('the job runs on the remote machine and not on the local one', async function () {
  const world = this.crossHost;
  await until(() => read(world.marker) !== '', () => 'the job to run');
  assert.strictEqual(read(world.marker), world.remote.home + '\n');
  await until(() => rel(world.remote, ['job', 'list']).includes('status=finished'), () => 'the remote job to finish');
});

Then('the local job list shows the job finished on host {string}', async function (alias) {
  const world = this.crossHost;
  serve(world, world.local);
  let line = '';
  await until(() => {
    line = rel(world.local, ['job', 'list']).split('\n').find((entry) => entry.includes(world.jobId)) || '';
    return line.includes('status=finished') && line.includes(`host=${alias}`);
  }, () => `the local job list, got ${JSON.stringify(line)}`);
});

Then('the local job finishes on the local machine', async function () {
  const world = this.crossHost;
  await until(() => rel(world.local, ['job', 'list']).includes('status=finished'), () => 'the local job to finish');
  assert.strictEqual(read(world.marker), world.local.home + '\n');
});

Then('nothing was sent over ssh', function () {
  assert.strictEqual(read(this.crossHost.sshLog), '');
});
