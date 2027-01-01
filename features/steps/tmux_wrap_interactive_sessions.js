const { Given, When, Then, BeforeAll, AfterAll, After } = require('@cucumber/cucumber');
const assert = require('assert');
const crypto = require('crypto');
const fs = require('fs');
const os = require('os');
const path = require('path');
const { spawn, spawnSync } = require('child_process');

const tags = '@tmux-wrap-interactive-sessions';
const terminalRelay = `
import fcntl, os, pty, select, struct, sys, termios
child, terminal = pty.fork()
if child == 0:
    os.execv(sys.argv[1], sys.argv[1:])
fcntl.ioctl(terminal, termios.TIOCSWINSZ, struct.pack('HHHH', 40, 160, 0, 0))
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
  buildDir = fs.mkdtempSync(path.join(os.tmpdir(), 'rel-tmux-bin-'));
  relBinary = path.join(buildDir, 'rel');
  const built = spawnSync('go', ['build', '-o', relBinary, './cmd/rel'], { encoding: 'utf8' });
  assert.strictEqual(built.status, 0, built.stderr);
});

AfterAll(function () {
  fs.rmSync(buildDir, { recursive: true, force: true });
});

After({ tags, timeout: 60000 }, async function () {
  const world = this.tmuxWrap;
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

Given('a tmux-wrap machine with a stub claude', function () {
  const root = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), 'rel-tmux-')));
  const world = {
    root,
    sockets: fs.mkdtempSync('/tmp/rel-tmux-sock-'),
    home: path.join(root, 'home'),
    bin: path.join(root, 'bin'),
    starts: path.join(root, 'starts.log'),
    db: path.join(root, 'relajo.db'),
    terminals: [],
  };
  this.tmuxWrap = world;
  for (const dir of [world.home, world.bin]) fs.mkdirSync(dir);
  fs.mkdirSync(path.join(world.home, '.config', 'relajo'), { recursive: true });
  fs.writeFileSync(path.join(world.home, '.config', 'relajo', 'config.toml'), `db = "${world.db}"\n[hosts.studio]\nssh = "bot@studio"\n`);
  script(path.join(world.bin, 'claude'), `name=outside-tmux
[ -z "$TMUX" ] || name=$(tmux display-message -p '#S')
echo "$$ $name $*" >> "${world.starts}"
echo HARNESS-READY
while read -r line; do echo "REPLY-$$-$line"; done`);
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

Given('the tmux-wrap target host has tmux', function () {
  const found = spawnSync('/bin/sh', ['-c', 'command -v tmux'], { encoding: 'utf8' });
  assert.strictEqual(found.status, 0, 'got no tmux on PATH, want tmux installed to run this scenario');
  fs.symlinkSync(found.stdout.trim(), path.join(this.tmuxWrap.bin, 'tmux'));
});

function starts(world) {
  return fs.existsSync(world.starts) ? fs.readFileSync(world.starts, 'utf8').trim().split('\n') : [];
}

async function shows(terminal, text) {
  while (!terminal.output.includes(text)) {
    assert.strictEqual(terminal.process.exitCode, null, `got ${JSON.stringify(terminal.output)}, want ${text}`);
    await new Promise((resolve) => setTimeout(resolve, 50));
  }
}

function openTerminal(world, args) {
  const child = spawn('python3', ['-I', '-c', terminalRelay, relBinary, '--db', world.db, ...args], { cwd: world.root, env: world.env });
  const terminal = { process: child, output: '', closed: new Promise((resolve) => child.on('close', resolve)) };
  for (const stream of [child.stdout, child.stderr]) stream.on('data', (data) => { terminal.output += data; });
  world.terminals.push(terminal);
  world.terminal = terminal;
  return terminal;
}

async function drop(terminal) {
  terminal.process.stdin.end();
  await terminal.closed;
}

Given('the tmux-wrap user opens a claude session with the alias {string}', { timeout: 60000 }, async function (alias) {
  await shows(openTerminal(this.tmuxWrap, ['sessions', 'open', 'claude', '--alias', alias]), 'HARNESS-READY');
});

Given('a tmux-wrap claude session {string} owned by a remote host', function (alias) {
  const world = this.tmuxWrap;
  world.remoteSession = { id: crypto.randomUUID(), namespace: 'default', harness: 'claude', host: 'studio', cwd: world.root };
  importRemoteSession(world);
  rel(world, ['sessions', 'alias', 'set', alias, world.remoteSession.id]);
});

function rel(world, args, input = '') {
  const result = spawnSync(relBinary, ['--db', world.db, ...args], { cwd: world.root, env: world.env, encoding: 'utf8', input, timeout: 40000 });
  assert.strictEqual(result.status, 0, `got exit ${result.status}: ${result.stdout}${result.stderr}, want 0`);
}

function importRemoteSession(world) {
  rel(world, ['sessions', 'import'], JSON.stringify([world.remoteSession]));
}

Given('the tmux-wrap session {string} has been idle past its cache lifetime', function (alias) {
  const world = this.tmuxWrap;
  const transcript = path.join(world.root, 'idle.jsonl');
  const aDayAgo = new Date(Date.now() - 24 * 60 * 60 * 1000).toISOString();
  fs.writeFileSync(transcript, `${JSON.stringify({ type: 'assistant', timestamp: aDayAgo })}\n`);
  rel(world, ['sessions', 'add', transcript, '--harness', 'claude', '--id', world.remoteSession.id]);
  importRemoteSession(world);
  const piped = spawnSync(relBinary, ['--db', this.tmuxWrap.db, 'sessions', 'resume', alias, '--print'], { env: this.tmuxWrap.env, encoding: 'utf8', timeout: 40000 });
  assert.ok(`${piped.stdout}${piped.stderr}`.includes('session cache expired'), `got ${piped.stdout}${piped.stderr}, want the session to be idle past its cache lifetime`);
});

When('the tmux-wrap terminal drops', { timeout: 60000 }, async function () {
  await drop(this.tmuxWrap.terminal);
});

When('the tmux-wrap user resumes {string} on a new terminal', { timeout: 60000 }, async function (alias) {
  await shows(openTerminal(this.tmuxWrap, ['sessions', 'resume', alias]), 'HARNESS-READY');
});

Then('the tmux-wrap harness runs inside the tmux session named after its session id', function () {
  const [line] = starts(this.tmuxWrap);
  const [, name] = line.split(' ');
  const sessionId = line.match(/--session-id (\S+)/)[1];
  assert.strictEqual(name, `rel-claude-${sessionId}`);
});

Then('the tmux-wrap harness runs outside tmux', function () {
  assert.strictEqual(starts(this.tmuxWrap)[0].split(' ')[1], 'outside-tmux');
});

Then('the tmux-wrap user is talking to the harness that was started first', { timeout: 60000 }, async function () {
  const world = this.tmuxWrap;
  const made = starts(world);
  assert.strictEqual(made.length, 1, `got harness starts ${JSON.stringify(made)}, want one`);
  world.terminal.process.stdin.write('ping\r');
  await shows(world.terminal, `REPLY-${made[0].split(' ')[0]}-ping`);
});
