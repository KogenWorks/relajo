const { Given, When, Then, BeforeAll, AfterAll, After } = require('@cucumber/cucumber');
const assert = require('assert');
const crypto = require('crypto');
const fs = require('fs');
const os = require('os');
const path = require('path');
const { spawn, spawnSync } = require('child_process');

const terminalRelay = `
import os, pty, select, sys
child, terminal = pty.fork()
if child == 0:
    os.execv(sys.argv[1], sys.argv[1:])
watched = [0, terminal]
while True:
    ready = select.select(watched, [], [])[0]
    if 0 in ready:
        typed = os.read(0, 4096)
        if not typed:
            os.close(terminal)
            break
        os.write(terminal, typed)
    if terminal in ready:
        try:
            chunk = os.read(terminal, 4096)
        except OSError:
            break
        if not chunk:
            break
        os.write(1, chunk)
status = os.waitpid(child, 0)[1]
sys.exit(os.waitstatus_to_exitcode(status) & 255)
`;
const bindSocket = `
import os, socket, sys
os.chdir(sys.argv[1])
socket.socket(socket.AF_UNIX).bind("default")
`;
const attached = 'ATTACHED-TO-LIVE-SESSION';
let buildDir;
let relBinary;

BeforeAll({ timeout: 600000 }, function () {
  buildDir = fs.mkdtempSync(path.join(os.tmpdir(), 'rel-live-attach-bin-'));
  relBinary = path.join(buildDir, 'rel');
  const built = spawnSync('go', ['build', '-o', relBinary, './cmd/rel'], { encoding: 'utf8' });
  assert.strictEqual(built.status, 0, built.stderr);
});

AfterAll(function () {
  fs.rmSync(buildDir, { recursive: true, force: true });
});

After(function () {
  const world = this.liveAttach;
  if (!world) return;
  if (world.terminal) world.terminal.process.kill('SIGKILL');
  for (const line of lines(world.attaches)) {
    try { process.kill(Number(line.split(' ')[0]), 'SIGKILL'); } catch {}
  }
  if (world.harness) world.harness.kill('SIGKILL');
  fs.rmSync(world.root, { recursive: true, force: true, maxRetries: 10, retryDelay: 100 });
});

function script(file, body) {
  fs.writeFileSync(file, `#!/bin/sh\n${body}\n`, { mode: 0o755 });
}

function lines(file) {
  return fs.existsSync(file) ? fs.readFileSync(file, 'utf8').trim().split('\n').filter(Boolean) : [];
}

function setUp(alias, place) {
  const root = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), 'rel-live-attach-')));
  const world = {
    root,
    home: path.join(root, 'home'),
    bin: path.join(root, 'bin'),
    sockets: path.join(root, 'sockets'),
    starts: path.join(root, 'starts.log'),
    attaches: path.join(root, 'attaches.log'),
    panes: path.join(root, 'panes'),
    db: path.join(root, 'relajo.db'),
    id: crypto.randomUUID(),
    place,
  };
  const socketDir = path.join(world.sockets, `tmux-${process.getuid()}`);
  for (const dir of [world.bin, path.join(world.home, '.config', 'relajo'), socketDir]) fs.mkdirSync(dir, { recursive: true, mode: 0o700 });
  const bound = spawnSync('python3', ['-I', '-c', bindSocket, socketDir], { encoding: 'utf8' });
  assert.strictEqual(bound.status, 0, bound.stderr);
  fs.writeFileSync(path.join(world.home, '.config', 'relajo', 'config.toml'), `db = "${world.db}"\n[hosts.studio]\nssh = "bot@studio"\n`);
  script(path.join(world.bin, 'claude'), `echo "$*" >> "${world.starts}"
[ -z "$STAY_LIVE" ] || while :; do sleep 1; done
echo HARNESS-READY`);
  script(path.join(world.bin, 'tmux'), `while [ $# -gt 0 ]; do
  case "$1" in
    -S|-L) shift 2 ;;
    list-panes) cat "${world.panes}" 2>/dev/null; exit 0 ;;
    attach|attach-session)
      echo "$$ $*" >> "${world.attaches}"
      echo ${attached}
      read -r key
      exit 0 ;;
    *) exit 1 ;;
  esac
done
exit 1`);
  script(path.join(world.bin, 'login-shell'), `exec /bin/sh -c "$2"`);
  script(path.join(world.bin, 'ssh'), `while [ $# -gt 0 ]; do
  case "$1" in
    -o) shift 2 ;;
    bot@studio) shift; break ;;
    *) shift ;;
  esac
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
  const host = place === 'remote' ? 'studio' : os.hostname();
  world.session = { id: world.id, namespace: 'default', harness: 'claude', host, cwd: world.root };
  rel(world, ['sessions', 'import'], JSON.stringify([world.session]));
  rel(world, ['sessions', 'alias', 'set', alias, world.id]);
  return world;
}

function rel(world, args, input = '') {
  const result = spawnSync(relBinary, ['--db', world.db, ...args], { cwd: world.root, env: world.env, encoding: 'utf8', input, timeout: 40000 });
  assert.strictEqual(result.status, 0, `got exit ${result.status}: ${result.stdout}${result.stderr}, want 0`);
}

async function until(condition, message) {
  const deadline = Date.now() + 40000;
  while (!condition()) {
    assert.ok(Date.now() < deadline, message());
    await new Promise((resolve) => setTimeout(resolve, 50));
  }
}

Given('live-attach: a claude session {string} owned by the {word} host is live in the background multiplexer', { timeout: 60000 }, async function (alias, place) {
  const world = setUp(alias, place);
  this.liveAttach = world;
  world.harness = spawn(path.join(world.bin, 'claude'), ['--session-id', world.id], { env: { ...world.env, STAY_LIVE: '1' }, stdio: 'ignore' });
  fs.writeFileSync(world.panes, `${world.harness.pid} $0:@0.%0\n`);
  await until(() => lines(world.starts).length === 1, () => 'got no live harness, want one');
});

Given('live-attach: a claude session {string} owned by the {word} host is not live, while the multiplexer holds other work', function (alias, place) {
  const world = setUp(alias, place);
  this.liveAttach = world;
  fs.writeFileSync(world.panes, `${process.pid} $0:@0.%0\n`);
});

Given('live-attach: the session is recently used', function () {});

Given('live-attach: the session is past its cache lifetime', function () {
  const world = this.liveAttach;
  const transcript = path.join(world.root, 'idle.jsonl');
  const aDayAgo = new Date(Date.now() - 24 * 60 * 60 * 1000).toISOString();
  fs.writeFileSync(transcript, `${JSON.stringify({ type: 'assistant', timestamp: aDayAgo })}\n`);
  rel(world, ['sessions', 'add', transcript, '--harness', 'claude', '--id', world.id]);
  rel(world, ['sessions', 'import'], JSON.stringify([world.session]));
});

function openTerminal(world, alias) {
  const child = spawn('python3', ['-I', '-c', terminalRelay, relBinary, '--db', world.db, 'sessions', 'resume', alias], { cwd: world.root, env: world.env });
  const terminal = { process: child, output: '', status: null };
  for (const stream of [child.stdout, child.stderr]) stream.on('data', (data) => { terminal.output += data; });
  terminal.closed = new Promise((resolve) => child.on('close', (status) => { terminal.status = status; resolve(); }));
  world.terminal = terminal;
  return terminal;
}

When(/^live-attach: the user resumes "([^"]*)" and then (detaches|closes the terminal)$/, { timeout: 60000 }, async function (alias, leaves) {
  const terminal = openTerminal(this.liveAttach, alias);
  await until(
    () => terminal.output.includes(attached) || terminal.status !== null,
    () => `got ${JSON.stringify(terminal.output)}, want the running session to be attached`,
  );
  if (leaves === 'detaches') terminal.process.stdin.write('d\n');
  else terminal.process.stdin.end();
  await terminal.closed;
});

When('live-attach: the user resumes {string}', { timeout: 60000 }, async function (alias) {
  await openTerminal(this.liveAttach, alias).closed;
});

Then('live-attach: the terminal was attached to the running session', function () {
  const { attaches, terminal } = this.liveAttach;
  assert.ok(terminal.output.includes(attached), `got ${JSON.stringify(terminal.output)}, want an attached terminal`);
  assert.strictEqual(lines(attaches).length, 1, `got attaches ${JSON.stringify(lines(attaches))}, want 1`);
  assert.ok(lines(attaches)[0].includes('%0'), `got ${lines(attaches)[0]}, want the pane running the session`);
});

Then('live-attach: a one-line detach note is shown before the terminal is attached to the running session', function () {
  const { output } = this.liveAttach.terminal;
  assert.ok(output.includes(attached), `got ${JSON.stringify(output)}, want an attached terminal`);
  const before = output.slice(0, output.indexOf(attached)).split('\n').filter((line) => /detach/i.test(line));
  assert.strictEqual(before.length, 1, `got ${JSON.stringify(output)}, want one detach note line before attaching`);
  assert.match(before[0], /running/);
});

Then('live-attach: the harness was started only once', function () {
  const got = lines(this.liveAttach.starts);
  assert.strictEqual(got.length, 1, `got harness starts ${JSON.stringify(got)}, want 1`);
});

Then('live-attach: the session is still running', function () {
  const { harness } = this.liveAttach;
  assert.strictEqual(harness.exitCode, null, `got harness exit ${harness.exitCode}, want it running`);
  assert.strictEqual(harness.signalCode, null, `got harness signal ${harness.signalCode}, want it running`);
  assert.doesNotThrow(() => process.kill(harness.pid, 0));
});

Then('live-attach: the harness resumed the session directly, without attaching', function () {
  const world = this.liveAttach;
  const got = lines(world.starts);
  assert.strictEqual(got.length, 1, `got harness starts ${JSON.stringify(got)} with ${JSON.stringify(world.terminal.output)}, want 1`);
  assert.ok(got[0].includes(`--resume ${world.id}`), `got ${got[0]}, want a resume of ${world.id}`);
  assert.deepStrictEqual(lines(world.attaches), [], 'got an attach, want none');
});

Then('live-attach: rel exits with status {int}', function (status) {
  const { terminal } = this.liveAttach;
  assert.strictEqual(terminal.status, status, `got exit ${terminal.status} with ${JSON.stringify(terminal.output)}, want ${status}`);
});
