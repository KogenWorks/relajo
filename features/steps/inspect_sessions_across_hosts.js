const { Given, When, Then, BeforeAll, AfterAll, After } = require('@cucumber/cucumber');
const assert = require('assert');
const crypto = require('crypto');
const fs = require('fs');
const os = require('os');
const path = require('path');
const { spawnSync } = require('child_process');

let buildDir;
let relBinary;

BeforeAll({ timeout: 600000 }, function () {
  buildDir = fs.mkdtempSync(path.join(os.tmpdir(), 'rel-inspect-bin-'));
  relBinary = path.join(buildDir, 'rel');
  const built = spawnSync('go', ['build', '-o', relBinary, './cmd/rel'], { encoding: 'utf8' });
  assert.strictEqual(built.status, 0, built.stderr);
});

AfterAll(function () {
  fs.rmSync(buildDir, { recursive: true, force: true });
});

After(function () {
  if (this.inspect) fs.rmSync(this.inspect.root, { recursive: true, force: true });
});

function machine(root, name, config) {
  const home = path.join(root, name, 'home');
  const bin = path.join(root, name, 'bin');
  fs.mkdirSync(path.join(home, '.config', 'relajo'), { recursive: true });
  fs.mkdirSync(bin, { recursive: true });
  fs.writeFileSync(path.join(home, '.config', 'relajo', 'config.toml'), `db = "${path.join(root, name, 'relajo.db')}"\n${config}`);
  fs.symlinkSync(relBinary, path.join(bin, 'rel'));
  const env = Object.fromEntries(Object.entries(process.env).filter(([key]) => !key.startsWith('RELAJO_')));
  env.HOME = home;
  env.PATH = bin + path.delimiter + process.env.PATH;
  return { home, bin, env, dir: path.join(root, name) };
}

function rel(on, args, input = '') {
  return spawnSync(relBinary, args, { cwd: on.dir, env: on.env, encoding: 'utf8', input, timeout: 40000 });
}

function ok(on, args, input) {
  const result = rel(on, args, input);
  assert.strictEqual(result.status, 0, `got exit ${result.status} from rel ${args.join(' ')}: ${result.stdout}${result.stderr}, want 0`);
  return result.stdout;
}

function addSession(on, id, prompt, tools) {
  const stamp = (secondsAgo) => new Date(Date.now() - secondsAgo * 1000).toISOString().replace(/\.\d+Z$/, 'Z');
  const lines = [{ type: 'user', timestamp: stamp(90), message: { content: prompt } }];
  tools.forEach((name, index) => {
    lines.push({ type: 'assistant', timestamp: stamp(60 - index * 10), message: { content: [{ type: 'tool_use', id: `call-${index}`, name, input: {} }] } });
    lines.push({ type: 'user', timestamp: stamp(55 - index * 10), message: { content: [{ type: 'tool_result', tool_use_id: `call-${index}`, content: 'done' }] } });
  });
  const transcript = path.join(on.dir, `${id}.jsonl`);
  fs.writeFileSync(transcript, lines.map((line) => JSON.stringify(line)).join('\n') + '\n');
  ok(on, ['sessions', 'add', transcript, '--harness', 'claude', '--id', id]);
  return lines;
}

function setUp(world) {
  const root = fs.mkdtempSync(path.join(os.tmpdir(), 'rel-inspect-'));
  const sshLog = path.join(root, 'ssh.log');
  const local = machine(root, 'local', '[hosts.farbox]\nssh = "bot@farbox"\n');
  const remote = machine(root, 'remote', '');
  world.inspect = { root, sshLog, local, remote, id: crypto.randomUUID() };
  stubSSH(world, `[ "$1" = "bot@farbox" ] || exit 255\nshift\ncd "${remote.dir}" && HOME="${remote.home}" PATH="${remote.env.PATH}" exec sh -c "$*"`);
}

function stubSSH(world, body) {
  const { local, sshLog } = world.inspect;
  fs.writeFileSync(path.join(local.bin, 'ssh'), `#!/bin/sh\nprintf '%s\\n' "$*" >> "${sshLog}"\n${body}\n`, { mode: 0o755 });
}

Given('a session that the local database records on a configured remote host with stale cached state', function () {
  setUp(this);
  const { local, remote, id } = this.inspect;
  addSession(remote, id, 'repair the billing export', ['Grep', 'Edit']);
  const rows = JSON.parse(ok(remote, ['sessions', 'export']));
  for (const row of rows) Object.assign(row, { host: 'farbox', state: 'working', summary: 'stale cached summary' });
  ok(local, ['sessions', 'import'], JSON.stringify(rows));
});

Given('the remote host refuses ssh', function () {
  stubSSH(this, 'echo "connection refused" >&2\nexit 255');
});

Given('the remote host never answers', function () {
  stubSSH(this, 'sleep 60');
});

Given('a local session whose transcript has a user prompt and tool calls', function () {
  setUp(this);
  const { local, id } = this.inspect;
  const lines = addSession(local, id, 'repair the billing export', ['Grep', 'Edit']);
  this.inspect.lastToolTime = lines[3].timestamp;
});

When('I check and show that session from the local machine', { timeout: 90000 }, function () {
  const { local, id } = this.inspect;
  this.inspect.check = rel(local, ['check', id]);
  this.inspect.show = rel(local, ['sessions', 'show', id]);
});

Then('both commands report the live state, last action and summary from the remote host', function () {
  const { check, show, sshLog } = this.inspect;
  assert.strictEqual(check.status, 0, `got ${check.stdout}${check.stderr}, want check to succeed`);
  assert.strictEqual(show.status, 0, `got ${show.stdout}${show.stderr}, want show to succeed`);
  assert.match(check.stdout, /state=working last_action=Edit .*summary=".*repair the billing export/);
  const shown = JSON.parse(show.stdout);
  assert.strictEqual(shown.state, 'working');
  assert.strictEqual(shown.last_action, 'Edit');
  assert.ok(shown.summary.includes('repair the billing export'), `got summary ${shown.summary}, want the remote prompt`);
  assert.ok(fs.readFileSync(sshLog, 'utf8').includes('bot@farbox'), 'got no ssh call, want one to bot@farbox');
});

Then('both commands fail saying the host is unreachable without showing the stale state', function () {
  for (const result of [this.inspect.check, this.inspect.show]) {
    assert.ok(result.status > 0, `got exit ${result.status}: ${result.stdout}, want a failure`);
    assert.match(result.stdout, /host "farbox" unreachable/);
    assert.ok(!result.stdout.includes('stale cached summary') && !result.stdout.includes('state=working'), `got ${result.stdout}, want no cached state`);
  }
});

Then('check prints the last tool name and time', function () {
  const { check, lastToolTime } = this.inspect;
  assert.strictEqual(check.status, 0, `got ${check.stdout}${check.stderr}, want check to succeed`);
  assert.ok(check.stdout.includes(`last_action=Edit time=${lastToolTime}`), `got ${check.stdout}, want last_action=Edit time=${lastToolTime}`);
});

Then('show summarizes the prompt', function () {
  const { show } = this.inspect;
  assert.strictEqual(show.status, 0, `got ${show.stdout}${show.stderr}, want show to succeed`);
  const shown = JSON.parse(show.stdout);
  assert.strictEqual(shown.summary, 'User: repair the billing export');
  assert.strictEqual(shown.last_action, 'Edit');
});

Then('nothing was sent to a remote host', function () {
  assert.ok(!fs.existsSync(this.inspect.sshLog), 'got ssh calls, want none');
});
