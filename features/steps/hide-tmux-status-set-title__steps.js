const { Given, When, Then, BeforeAll, AfterAll, After } = require('@cucumber/cucumber');
const assert = require('assert');
const crypto = require('crypto');
const fs = require('fs');
const os = require('os');
const path = require('path');
const { spawn, spawnSync } = require('child_process');

const terminalRelay = `
import fcntl, os, pty, select, struct, sys, termios
child, terminal = pty.fork()
if child == 0:
    sys.stdin.buffer.raw.read(1)
    os.execv(sys.argv[1], sys.argv[1:])
fcntl.ioctl(terminal, termios.TIOCSWINSZ, struct.pack('HHHH', 40, 160, 0, 0))
os.write(terminal, os.read(0, 1) + b'\\n')
while True:
    ready = select.select([0, terminal], [], [])[0]
    if 0 in ready:
        typed = os.read(0, 4096)
        if not typed:
            break
        os.write(terminal, typed)
    if terminal in ready:
        try:
            shown = os.read(terminal, 4096)
        except OSError:
            break
        if not shown:
            break
        os.write(1, shown)
os.close(terminal)
os.waitpid(child, 0)
`;
let buildDir;
let relBinary;

BeforeAll({ timeout: 600000 }, function () {
  buildDir = fs.mkdtempSync(path.join(os.tmpdir(), 'rel-status-bin-'));
  relBinary = path.join(buildDir, 'rel');
  const built = spawnSync('go', ['build', '-o', relBinary, './cmd/rel'], { encoding: 'utf8' });
  assert.strictEqual(built.status, 0, built.stderr);
});

AfterAll(function () {
  fs.rmSync(buildDir, { recursive: true, force: true });
});

After({ timeout: 60000 }, async function () {
  const world = this.statusTitle;
  if (!world) return;
  for (const terminal of world.terminals) await drop(terminal);
  for (const socketDir of fs.readdirSync(world.sockets)) {
    for (const socket of fs.readdirSync(path.join(world.sockets, socketDir))) {
      spawnSync('tmux', ['-S', path.join(world.sockets, socketDir, socket), 'kill-server']);
    }
  }
  for (const dir of [world.root, world.sockets]) fs.rmSync(dir, { recursive: true, force: true, maxRetries: 10, retryDelay: 100 });
});

function script(file, body) {
  fs.writeFileSync(file, `#!/bin/sh\n${body}\n`, { mode: 0o755 });
}

Given('hide-tmux-status-set-title: a machine with tmux and a stub claude', function () {
  const found = spawnSync('/bin/sh', ['-c', 'command -v tmux'], { encoding: 'utf8' });
  assert.strictEqual(found.status, 0, 'got no tmux on PATH, want tmux installed to run this scenario');
  const root = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), 'rel-status-')));
  const world = {
    root,
    sockets: fs.mkdtempSync('/tmp/rel-status-sock-'),
    home: path.join(root, 'home'),
    bin: path.join(root, 'bin'),
    starts: path.join(root, 'starts.log'),
    db: path.join(root, 'relajo.db'),
    terminals: [],
    asked: 0,
  };
  this.statusTitle = world;
  for (const dir of [world.bin, path.join(world.home, '.config', 'relajo')]) fs.mkdirSync(dir, { recursive: true });
  fs.writeFileSync(path.join(world.home, '.config', 'relajo', 'config.toml'), `db = "${world.db}"\n[hosts.studio]\nssh = "bot@studio"\n`);
  fs.symlinkSync(found.stdout.trim(), path.join(world.bin, 'tmux'));
  script(path.join(world.bin, 'claude'), `echo "$$ $*" >> "${world.starts}"
echo HARNESS-READY
while read -r line; do echo "SIZE-$line-$(stty size | tr ' ' x)-END"; done`);
  script(path.join(world.bin, 'login-shell'), `exec /bin/sh -c "$2"`);
  script(path.join(world.bin, 'ssh'), `while [ $# -gt 0 ]; do
  case "$1" in
    -t) ;;
    -o) shift ;;
    bot@studio) shift; break ;;
    *) exit 255 ;;
  esac
  shift
done
case "$*" in
  hostname) echo studio-box.local ;;
  "rel sessions export"*) echo '[]' ;;
  "rel sessions import"*) cat > /dev/null ;;
  *) SHELL="${world.bin}/login-shell" exec /bin/sh -c "$*" ;;
esac`);
  world.env = {
    HOME: world.home,
    PATH: `${world.bin}:/usr/bin:/bin:/usr/sbin:/sbin`,
    TERM: 'xterm-256color',
    LANG: 'en_US.UTF-8',
    TMUX_TMPDIR: world.sockets,
  };
});

function starts(world) {
  return fs.existsSync(world.starts) ? fs.readFileSync(world.starts, 'utf8').trim().split('\n') : [];
}

function pause() {
  return new Promise((resolve) => setTimeout(resolve, 100));
}

async function openTerminal(world, args) {
  const child = spawn('python3', ['-I', '-c', terminalRelay, relBinary, '--db', world.db, ...args], { cwd: world.root, env: world.env });
  const terminal = { process: child, output: '', closed: new Promise((resolve) => child.on('close', resolve)) };
  for (const stream of [child.stdout, child.stderr]) {
    stream.setEncoding('utf8');
    stream.on('data', (data) => { terminal.output += data; });
  }
  child.stdin.write('g');
  world.terminals.push(terminal);
  world.terminal = terminal;
  while (!terminal.output.includes('HARNESS-READY')) {
    assert.strictEqual(child.exitCode, null, `got ${JSON.stringify(terminal.output)}, want HARNESS-READY`);
    await pause();
  }
}

async function drop(terminal) {
  terminal.process.stdin.end();
  await terminal.closed;
}

function rel(world, args, input = '') {
  const result = spawnSync(relBinary, ['--db', world.db, ...args], { cwd: world.root, env: world.env, encoding: 'utf8', input, timeout: 40000 });
  assert.strictEqual(result.status, 0, `got exit ${result.status}: ${result.stdout}${result.stderr}, want 0`);
}

function register(world, id, host) {
  rel(world, ['sessions', 'import'], JSON.stringify([{ id, namespace: 'default', harness: 'claude', host, cwd: world.root }]));
}

When('hide-tmux-status-set-title: the user opens a claude session with the alias {string}', { timeout: 60000 }, async function (alias) {
  const world = this.statusTitle;
  await openTerminal(world, ['sessions', 'open', 'claude', '--alias', alias]);
  world.sessionId = starts(world)[0].match(/--session-id (\S+)/)[1];
});

When('hide-tmux-status-set-title: the user opens a claude session without an alias', { timeout: 60000 }, async function () {
  const world = this.statusTitle;
  await openTerminal(world, ['sessions', 'open', 'claude']);
  world.sessionId = starts(world)[0].match(/--session-id (\S+)/)[1];
});

When('hide-tmux-status-set-title: the terminal drops', { timeout: 60000 }, async function () {
  await drop(this.statusTitle.terminal);
});

When('hide-tmux-status-set-title: the user names that session {string} and resumes it on a new terminal', { timeout: 60000 }, async function (alias) {
  const world = this.statusTitle;
  register(world, world.sessionId, os.hostname());
  rel(world, ['sessions', 'alias', 'set', alias, world.sessionId]);
  await openTerminal(world, ['sessions', 'resume', alias]);
});

Given('hide-tmux-status-set-title: a claude session owned by a remote host', function () {
  const world = this.statusTitle;
  world.sessionId = crypto.randomUUID();
  register(world, world.sessionId, 'studio');
});

When('hide-tmux-status-set-title: the user resumes that session by id', { timeout: 60000 }, async function () {
  const world = this.statusTitle;
  await openTerminal(world, ['sessions', 'resume', world.sessionId]);
});

Then('hide-tmux-status-set-title: the harness has all {int} terminal rows', { timeout: 60000 }, async function (rows) {
  const world = this.statusTitle;
  const want = `${rows}x160`;
  let got = 'no answer';
  for (const deadline = Date.now() + 5000; got !== want && Date.now() < deadline;) {
    const asked = `q${++world.asked}`;
    world.terminal.process.stdin.write(`${asked}\r`);
    const answer = new RegExp(`SIZE-${asked}-(\\d+x\\d+)-END`);
    while (!answer.test(world.terminal.output) && Date.now() < deadline) await pause();
    got = world.terminal.output.match(answer)?.[1] ?? got;
    await pause();
  }
  assert.strictEqual(got, want, `got a harness terminal of ${got}, want ${want}`);
});

function titleSetByTmux(output) {
  const attached = output.indexOf('\x1b[?1049h');
  if (attached < 0) return undefined;
  return [...output.slice(attached).matchAll(/\x1b\][02];([^\x07]*)\x07/g)].at(-1)?.[1];
}

Then('hide-tmux-status-set-title: the tmux sets the terminal title to {string}', { timeout: 60000 }, async function (template) {
  const world = this.statusTitle;
  const want = template.replace('SHORT-ID', () => world.sessionId.slice(0, 8)).replace('HOST', () => os.hostname());
  for (const deadline = Date.now() + 5000; titleSetByTmux(world.terminal.output) !== want && Date.now() < deadline;) await pause();
  const got = titleSetByTmux(world.terminal.output);
  assert.strictEqual(got, want, `got title ${JSON.stringify(got)} after tmux attached, want ${JSON.stringify(want)}`);
});

Then('hide-tmux-status-set-title: the harness was started only once', function () {
  const made = starts(this.statusTitle);
  assert.strictEqual(made.length, 1, `got harness starts ${JSON.stringify(made)}, want one`);
});
