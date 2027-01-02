const { Given, When, Then, BeforeAll, AfterAll, After } = require('@cucumber/cucumber');
const assert = require('assert');
const crypto = require('crypto');
const fs = require('fs');
const os = require('os');
const path = require('path');
const { spawnSync } = require('child_process');

const runOnPseudoTerminal = `
import os, pty, sys
child, terminal = pty.fork()
if child == 0:
    os.execv(sys.argv[1], sys.argv[1:])
while True:
    try:
        chunk = os.read(terminal, 4096)
    except OSError:
        break
    if not chunk:
        break
    os.write(1, chunk)
sys.exit(os.waitstatus_to_exitcode(os.waitpid(child, 0)[1]))
`;
let buildDir;
let relBinary;

BeforeAll({ timeout: 600000 }, function () {
  buildDir = fs.mkdtempSync(path.join(os.tmpdir(), 'rel-direct-ssh-bin-'));
  relBinary = path.join(buildDir, 'rel');
  const built = spawnSync('go', ['build', '-o', relBinary, './cmd/rel'], { encoding: 'utf8' });
  assert.strictEqual(built.status, 0, built.stderr);
});

AfterAll(function () {
  fs.rmSync(buildDir, { recursive: true, force: true });
});

After(function () {
  if (this.directSsh) fs.rmSync(this.directSsh.root, { recursive: true, force: true, maxRetries: 10, retryDelay: 100 });
});

function stubSsh(connections, statuses, loginShell) {
  const fs = require('fs');
  const { spawnSync } = require('child_process');
  const args = process.argv.slice(2);
  const destination = args.indexOf('bot@studio');
  if (destination < 0) process.exit(255);
  const flags = args.slice(0, destination);
  const command = args.slice(destination + 1).join(' ');
  if (!flags.includes('-t')) {
    if (command === 'hostname') process.stdout.write('studio-box.local\n');
    else if (command.startsWith('rel sessions export')) process.stdout.write('[]\n');
    else if (command.startsWith('rel sessions import')) fs.readFileSync(0);
    else process.exit(1);
    process.exit(0);
  }
  const made = fs.existsSync(connections) ? fs.readFileSync(connections, 'utf8').trim().split('\n').length : 0;
  fs.appendFileSync(connections, `${JSON.stringify({ flags, command, at: Date.now() })}\n`);
  const ran = spawnSync('/bin/sh', ['-c', command], { stdio: 'inherit', env: { ...process.env, SHELL: loginShell } });
  const planned = fs.existsSync(statuses) ? fs.readFileSync(statuses, 'utf8').trim().split(' ') : [];
  process.exit(made < planned.length ? Number(planned[made]) : ran.status);
}

function script(file, body) {
  fs.writeFileSync(file, `#!/bin/sh\n${body}\n`, { mode: 0o755 });
}

Given('direct-ssh: a machine with tmux installed, a stub claude and a stub ssh', function () {
  const root = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), 'rel-direct-ssh-')));
  const world = {
    root,
    home: path.join(root, 'home'),
    bin: path.join(root, 'bin'),
    starts: path.join(root, 'starts.log'),
    tmuxCalls: path.join(root, 'tmux.log'),
    connections: path.join(root, 'connections.log'),
    statuses: path.join(root, 'statuses'),
    db: path.join(root, 'relajo.db'),
  };
  this.directSsh = world;
  for (const dir of [world.bin, path.join(world.home, '.config', 'relajo')]) fs.mkdirSync(dir, { recursive: true });
  fs.writeFileSync(path.join(world.home, '.config', 'relajo', 'config.toml'), `db = "${world.db}"\n[hosts.studio]\nssh = "bot@studio"\n`);
  script(path.join(world.bin, 'claude'), `echo "$*" >> "${world.starts}"\necho HARNESS-READY`);
  script(path.join(world.bin, 'tmux'), `echo "$*" >> "${world.tmuxCalls}"
while [ $# -gt 0 ] && [ "$1" != -- ]; do shift; done
[ $# -gt 0 ] || exit 1
shift
for arg do
  [ "$arg" = ";" ] && break
  set -- "$@" "$arg"
  shift
done
exec "$1" "$2" "$3"`);
  script(path.join(world.bin, 'login-shell'), `exec /bin/sh -c "$2"`);
  const stubArguments = [world.connections, world.statuses, path.join(world.bin, 'login-shell')].map((value) => JSON.stringify(value));
  fs.writeFileSync(path.join(world.bin, 'ssh'), `#!${process.execPath}\n(${stubSsh.toString()})(${stubArguments.join(', ')});\n`, { mode: 0o755 });
  world.env = { HOME: world.home, PATH: `${world.bin}:/usr/bin:/bin:/usr/sbin:/sbin`, TERM: 'xterm-256color', LANG: 'en_US.UTF-8' };
});

function rel(world, args, input = '') {
  const result = spawnSync(relBinary, ['--db', world.db, ...args], { cwd: world.root, env: world.env, encoding: 'utf8', input, timeout: 40000 });
  assert.strictEqual(result.status, 0, `got exit ${result.status}: ${result.stdout}${result.stderr}, want 0`);
}

function onTerminal(world, args) {
  const result = spawnSync('python3', ['-I', '-c', runOnPseudoTerminal, relBinary, '--db', world.db, ...args], { cwd: world.root, env: world.env, encoding: 'utf8', input: '', timeout: 45000 });
  world.status = result.status;
  world.output = `${result.stdout}${result.stderr}`;
}

function lines(file) {
  return fs.existsSync(file) ? fs.readFileSync(file, 'utf8').trim().split('\n') : [];
}

Given('direct-ssh: a claude session {string} owned by the {word} host', function (alias, place) {
  const world = this.directSsh;
  world.sessionId = crypto.randomUUID();
  const host = place === 'remote' ? 'studio' : os.hostname();
  rel(world, ['sessions', 'import'], JSON.stringify([{ id: world.sessionId, namespace: 'default', harness: 'claude', host, cwd: world.root }]));
  rel(world, ['sessions', 'alias', 'set', alias, world.sessionId]);
});

Given('direct-ssh: the ssh connections end with the statuses {string}', function (statuses) {
  fs.writeFileSync(this.directSsh.statuses, statuses);
});

When('direct-ssh: the user opens a claude session with the alias {string}', { timeout: 60000 }, function (alias) {
  onTerminal(this.directSsh, ['sessions', 'open', 'claude', '--alias', alias]);
});

When('direct-ssh: the user resumes {string}', { timeout: 60000 }, function (alias) {
  onTerminal(this.directSsh, ['sessions', 'resume', alias]);
});

Then('direct-ssh: the harness ran once and tmux was never used', function () {
  const world = this.directSsh;
  assert.deepStrictEqual(lines(world.tmuxCalls), [], `got tmux calls, want none; output ${JSON.stringify(world.output)}`);
  assert.strictEqual(lines(world.starts).length, 1, `got output ${JSON.stringify(world.output)}, want one harness start`);
});

Then('direct-ssh: the tab title {string} is set', function (label) {
  const { output } = this.directSsh;
  const want = `\u001b]2;${label} (${os.hostname()})\u0007`;
  assert.ok(output.includes(want), `got ${JSON.stringify(output)}, want ${JSON.stringify(want)}`);
});

Then('direct-ssh: every ssh terminal connection sets {string} and {string}', function (interval, count) {
  const world = this.directSsh;
  const made = lines(world.connections).map((line) => JSON.parse(line));
  assert.ok(made.length > 0, `got no ssh terminal connection and output ${JSON.stringify(world.output)}, want one`);
  for (const { flags } of made) {
    const options = flags.filter((flag, at) => flags[at - 1] === '-o');
    assert.deepStrictEqual(options, [interval, count], `got ssh flags ${JSON.stringify(flags)}, want -o ${interval} -o ${count}`);
  }
});

Then('direct-ssh: rel exits with status {int}', function (status) {
  const { status: got, output } = this.directSsh;
  assert.strictEqual(got, status, `got exit ${got} with ${JSON.stringify(output)}, want ${status}`);
});

Then('direct-ssh: the same session was opened {int} times with a pause between connections', function (times) {
  const world = this.directSsh;
  const made = lines(world.connections).map((line) => JSON.parse(line));
  assert.strictEqual(made.length, times, `got ${made.length} connections with ${JSON.stringify(world.output)}, want ${times}`);
  assert.deepStrictEqual(lines(world.starts), Array(times).fill(`--resume ${world.sessionId}`));
  for (let i = 1; i < made.length; i++) {
    const gap = made[i].at - made[i - 1].at;
    assert.ok(gap >= 500, `got a gap of ${gap} ms between connections, want a backoff of at least 500 ms`);
  }
});
