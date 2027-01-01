const { Given, When, Then, Before, After, BeforeAll, AfterAll } = require('@cucumber/cucumber');
const assert = require('assert');
const crypto = require('crypto');
const fs = require('fs');
const os = require('os');
const path = require('path');
const { spawnSync, spawn } = require('child_process');

let buildDir;
let relBinary;

BeforeAll({ timeout: 600000 }, function () {
  buildDir = fs.mkdtempSync(path.join(os.tmpdir(), 'rel-sshmux-bin-'));
  relBinary = path.join(buildDir, 'rel');
  const built = spawnSync('go', ['build', '-o', relBinary, './cmd/rel'], { encoding: 'utf8' });
  assert.strictEqual(built.status, 0, built.stderr);
});

AfterAll(function () {
  fs.rmSync(buildDir, { recursive: true, force: true });
});

Before({ tags: '@ssh-mux' }, function () {
  this.sshMux = { root: fs.mkdtempSync(path.join(os.tmpdir(), 'rel-sshmux-')), sockets: [] };
});

After({ tags: '@ssh-mux' }, function () {
  for (const socket of this.sshMux.sockets) fs.rmSync(socket, { force: true });
  fs.rmSync(this.sshMux.root, { recursive: true, force: true });
});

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

Given('a sender machine with the remote host {string} reachable over a control-socket aware ssh', function (alias) {
  const world = this.sshMux;
  const destination = `bot@${alias}-${crypto.randomUUID()}`;
  world.destination = destination;
  world.sshLog = path.join(world.root, 'ssh.log');
  world.sender = machine(world.root, 'sender', `[hosts.${alias}]\nssh = "${destination}"\n`);
  world.remote = machine(world.root, 'remote', '');
  fs.writeFileSync(path.join(world.remote.bin, 'hostname'), `#!/bin/sh\necho ${alias}-box.local\n`, { mode: 0o755 });
  const fake = [
    '#!/bin/sh',
    'master=""; path=""',
    'while [ "$1" = "-o" ]; do',
    '  case "$2" in',
    '    ControlMaster=auto) master=auto ;;',
    '    ControlPath=*) path="${2#ControlPath=}" ;;',
    '  esac',
    '  shift 2',
    'done',
    'op=""',
    'if [ "$1" = "-O" ]; then op="$2"; shift 2; fi',
    'dest="$1"; shift',
    'state=none',
    'if [ "$master" = auto ] && [ -n "$path" ]; then',
    '  socket=$(printf %s "$path" | sed "s|%C|$(printf %s "$dest" | tr -c "A-Za-z0-9\\n" _)|")',
    '  if [ -n "$op" ]; then [ -e "$socket" ]; exit $?; fi',
    '  if [ -e "$socket" ]; then state=reused; else sleep 0.5; : > "$socket" && state=opened; fi',
    '  path="$socket"',
    'fi',
    `printf '%s %s\\n' "$state" "$path" >> "${world.sshLog}"`,
    `cd "${world.remote.work}" && HOME="${world.remote.home}" PATH="${world.remote.env.PATH}" exec sh -c "$*"`,
  ].join('\n');
  fs.writeFileSync(path.join(world.sender.bin, 'ssh'), fake + '\n', { mode: 0o755 });
});

function collectCalls(world) {
  const log = fs.existsSync(world.sshLog) ? fs.readFileSync(world.sshLog, 'utf8').trim() : '';
  world.calls = log === '' ? [] : log.split('\n').map((line) => {
    const space = line.indexOf(' ');
    return { state: line.slice(0, space), socket: line.slice(space + 1) };
  });
  for (const call of world.calls) if (call.state === 'opened') world.sockets.push(call.socket);
}

When('the sender runs {int} fleet refreshes one after another', { timeout: 120000 }, function (count) {
  const world = this.sshMux;
  for (let i = 0; i < count; i++) {
    const done = run(world.sender, ['fleet', '--refresh']);
    assert.strictEqual(done.status, 0, done.stdout + done.stderr);
  }
  collectCalls(world);
});

When('the sender runs {int} fleet refreshes at the same time', { timeout: 120000 }, async function (count) {
  const world = this.sshMux;
  rel(world.sender, ['sessions', 'export']);
  const runs = Array.from({ length: count }, () => new Promise((resolve) => {
    const child = spawn(relBinary, ['fleet', '--refresh'], { cwd: world.sender.work, env: world.sender.env });
    let output = '';
    child.stdout.on('data', (d) => { output += d; });
    child.stderr.on('data', (d) => { output += d; });
    child.on('close', (status) => resolve({ status, output }));
  }));
  for (const done of await Promise.all(runs)) assert.strictEqual(done.status, 0, done.output);
  collectCalls(world);
});

Then('exactly one ssh call opened a control socket', function () {
  const opened = this.sshMux.calls.filter((call) => call.state === 'opened');
  assert.strictEqual(opened.length, 1, `got ${opened.length} opened in ${JSON.stringify(this.sshMux.calls)}, want 1`);
});

Then('the first ssh call opened a control socket', function () {
  const { calls } = this.sshMux;
  assert.ok(calls.length > 0, 'got no ssh calls, want at least one');
  assert.strictEqual(calls[0].state, 'opened', `got ${JSON.stringify(calls[0])}, want a control socket opened`);
});

Then('every later ssh call reused the existing control socket', function () {
  const { calls } = this.sshMux;
  assert.ok(calls.length > 1, `got ${calls.length} ssh calls, want more than one`);
  const states = calls.slice(1).map((call) => call.state);
  assert.deepStrictEqual(states, states.map(() => 'reused'), `got states ${JSON.stringify(states)}, want all reused`);
});

Then('all ssh calls used the same control socket', function () {
  const sockets = new Set(this.sshMux.calls.map((call) => call.socket));
  assert.strictEqual(sockets.size, 1, `got sockets ${JSON.stringify([...sockets])}, want one`);
});
