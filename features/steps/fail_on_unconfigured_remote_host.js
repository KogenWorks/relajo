const { Given, When, Then, Before, After, BeforeAll, AfterAll } = require('@cucumber/cucumber');
const assert = require('assert');
const crypto = require('crypto');
const fs = require('fs');
const os = require('os');
const path = require('path');
const { spawnSync } = require('child_process');

let buildDir;
let relBinary;

BeforeAll({ timeout: 600000 }, function () {
  buildDir = fs.mkdtempSync(path.join(os.tmpdir(), 'rel-unconfigured-bin-'));
  relBinary = path.join(buildDir, 'rel');
  const built = spawnSync('go', ['build', '-o', relBinary, './cmd/rel'], { encoding: 'utf8' });
  assert.strictEqual(built.status, 0, built.stderr);
});

AfterAll(function () {
  fs.rmSync(buildDir, { recursive: true, force: true });
});

Before({ tags: '@unconfigured-host' }, function () {
  this.unconfiguredHost = { root: fs.mkdtempSync(path.join(os.tmpdir(), 'rel-unconfigured-')) };
});

After({ tags: '@unconfigured-host' }, function () {
  fs.rmSync(this.unconfiguredHost.root, { recursive: true, force: true });
});

function script(file, body) {
  fs.writeFileSync(file, `#!/bin/sh\n${body}\n`, { mode: 0o755 });
}

function machine(root, name, config) {
  const home = path.join(root, name, 'home');
  const bin = path.join(root, name, 'bin');
  const work = path.join(root, name, 'work');
  for (const dir of [path.join(home, '.config', 'relajo'), bin, work]) fs.mkdirSync(dir, { recursive: true });
  fs.writeFileSync(path.join(home, '.config', 'relajo', 'config.toml'), `db = "${path.join(root, name, 'relajo.db')}"\n${config}`);
  fs.symlinkSync(relBinary, path.join(bin, 'rel'));
  const env = Object.fromEntries(Object.entries(process.env).filter(([key]) => !key.startsWith('RELAJO_')));
  env.HOME = home;
  env.PATH = bin + path.delimiter + process.env.PATH;
  return { home, bin, work, env };
}

function run(on, args, input = '') {
  return spawnSync(relBinary, args, { cwd: on.work, env: on.env, encoding: 'utf8', input, timeout: 30000 });
}

function rel(on, args, input) {
  const result = run(on, args, input);
  assert.strictEqual(result.status, 0, `rel ${args.join(' ')}: ${result.stdout}${result.stderr}`);
  return result.stdout.trim();
}

function addSession(on) {
  const id = crypto.randomUUID();
  const transcript = path.join(on.work, 'session.jsonl');
  const line = { type: 'user', timestamp: new Date(Date.now() - 10 * 60 * 1000).toISOString(), message: { content: 'fix the bug' } };
  fs.writeFileSync(transcript, JSON.stringify(line) + '\n');
  rel(on, ['sessions', 'add', transcript, '--harness', 'claude', '--id', id]);
  return id;
}

function recordOnHost(from, to, host) {
  const rows = JSON.parse(rel(from, ['sessions', 'export']));
  for (const row of rows) row.host = host;
  rel(to, ['sessions', 'import'], JSON.stringify(rows));
}

function listed(on, sessionId) {
  return rel(on, ['message', 'list', '--session', sessionId]);
}

Given('a sender machine whose only configured remote host {string} has the hostname {string}', function (alias, hostname) {
  const world = this.unconfiguredHost;
  world.sshLog = path.join(world.root, 'ssh.log');
  world.sender = machine(world.root, 'sender', `[hosts.${alias}]\nssh = "bot@${alias}"\n`);
  world.remote = machine(world.root, 'remote', '');
  script(path.join(world.remote.bin, 'hostname'), `echo ${hostname}`);
  script(path.join(world.sender.bin, 'ssh'), [
    `printf '%s\\n' "$*" >> "${world.sshLog}"`,
    `[ "$1" = "bot@${alias}" ] || exit 255`,
    'shift',
    `cd "${world.remote.work}" && HOME="${world.remote.home}" PATH="${world.remote.env.PATH}" exec sh -c "$*"`,
  ].join('\n'));
});

Given('the sender knows a session recorded on the host {string}', function (host) {
  const world = this.unconfiguredHost;
  const elsewhere = machine(world.root, 'elsewhere', '');
  world.sessionId = addSession(elsewhere);
  recordOnHost(elsewhere, world.sender, host);
});

Given('the sender knows a session of its own', function () {
  const world = this.unconfiguredHost;
  world.sessionId = addSession(world.sender);
});

Given('the remote host has a session that the sender records on the host {string}', function (host) {
  const world = this.unconfiguredHost;
  world.sessionId = addSession(world.remote);
  recordOnHost(world.remote, world.sender, host);
});

When('the sender sends that session a peer message', function () {
  const world = this.unconfiguredHost;
  world.sent = run(world.sender, ['message', 'send', world.sessionId, 'are you there']);
});

Then('the send exits with a non-zero status', function () {
  const { status, stdout } = this.unconfiguredHost.sent;
  assert.ok(Number.isInteger(status) && status !== 0, `got status ${status} with output ${JSON.stringify(stdout)}, want non-zero`);
});

Then('the send reports that the host {string} is not configured', function (host) {
  const { stdout, stderr } = this.unconfiguredHost.sent;
  const output = stdout + stderr;
  assert.ok(output.includes(host) && output.includes('not configured'), `got output ${JSON.stringify(output)}, want ${host} reported as not configured`);
});

Then('the sender has no queued message for that session', function () {
  const world = this.unconfiguredHost;
  const messages = listed(world.sender, world.sessionId);
  assert.ok(!messages.includes('are you there'), `got messages ${JSON.stringify(messages)}, want none`);
});

Then('the send succeeds and the sender lists the message for that session', function () {
  const world = this.unconfiguredHost;
  assert.strictEqual(world.sent.status, 0, world.sent.stdout + world.sent.stderr);
  const messages = listed(world.sender, world.sessionId);
  assert.ok(messages.includes(world.sent.stdout.trim()) && messages.includes('are you there'), `got messages ${JSON.stringify(messages)}, want the sent message`);
});

Then('the remote host lists the message for that session', function () {
  const world = this.unconfiguredHost;
  const messages = listed(world.remote, world.sessionId);
  assert.ok(messages.includes('are you there'), `got remote messages ${JSON.stringify(messages)}, want the sent message`);
});

Then('nothing was forwarded to the remote host', function () {
  const world = this.unconfiguredHost;
  const calls = fs.existsSync(world.sshLog) ? fs.readFileSync(world.sshLog, 'utf8') : '';
  assert.ok(!calls.includes('are you there'), `got ssh calls ${JSON.stringify(calls)}, want no forwarded message`);
});
