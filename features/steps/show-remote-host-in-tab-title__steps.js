const { Given, When, Then, BeforeAll, AfterAll, After } = require('@cucumber/cucumber');
const assert = require('assert');
const crypto = require('crypto');
const fs = require('fs');
const os = require('os');
const path = require('path');
const { spawnSync } = require('child_process');

const tags = '@show-remote-host-in-tab-title';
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
  buildDir = fs.mkdtempSync(path.join(os.tmpdir(), 'rel-host-title-bin-'));
  relBinary = path.join(buildDir, 'rel');
  const built = spawnSync('go', ['build', '-o', relBinary, './cmd/rel'], { encoding: 'utf8' });
  assert.strictEqual(built.status, 0, built.stderr);
});

AfterAll(function () {
  fs.rmSync(buildDir, { recursive: true, force: true });
});

After({ tags }, function () {
  if (this.hostTitle) fs.rmSync(this.hostTitle.root, { recursive: true, force: true, maxRetries: 10, retryDelay: 100 });
});

function script(file, body) {
  fs.writeFileSync(file, `#!/bin/sh\n${body}\n`, { mode: 0o755 });
}

function setUp(recordedHost) {
  const root = fs.mkdtempSync(path.join(os.tmpdir(), 'rel-host-title-'));
  const world = {
    root,
    home: path.join(root, 'home'),
    bin: path.join(root, 'bin'),
    remoteBin: path.join(root, 'remote-bin'),
    calls: path.join(root, 'calls.log'),
    id: crypto.randomUUID(),
  };
  for (const dir of [world.home, world.bin, world.remoteBin]) fs.mkdirSync(dir);
  fs.mkdirSync(path.join(world.home, '.config', 'relajo'), { recursive: true });
  fs.writeFileSync(path.join(world.home, '.config', 'relajo', 'config.toml'), `db = "${path.join(root, 'relajo.db')}"\n[hosts.studio]\nssh = "bot@studio"\n`);
  script(path.join(world.bin, 'claude'), `echo local >> "${world.calls}"`);
  script(path.join(world.remoteBin, 'claude'), `echo remote >> "${world.calls}"`);
  script(path.join(root, 'login-shell'), `PATH="${world.remoteBin}:/usr/bin:/bin"\nexport PATH\nexec /bin/sh -c "$2"`);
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
  *) SHELL="${path.join(root, 'login-shell')}" exec /bin/sh -c "$*" ;;
esac`);
  world.env = { HOME: world.home, PATH: `${world.bin}:/usr/bin:/bin:/usr/sbin:/sbin`, TMUX_TMPDIR: root };
  rel(world, ['sessions', 'import'], JSON.stringify([{ id: world.id, namespace: 'default', harness: 'claude', host: recordedHost, cwd: root }]));
  return world;
}

function rel(world, args, input) {
  const result = spawnSync(relBinary, args, { cwd: world.root, env: world.env, encoding: 'utf8', input, timeout: 40000 });
  assert.strictEqual(result.status, 0, `got exit ${result.status} from rel ${args.join(' ')}: ${result.stdout}${result.stderr}, want 0`);
}

Given('a host-titled session whose recorded owner is the remote host {string}', { timeout: 90000 }, function (host) {
  this.hostTitle = setUp(host);
});

Given('a host-titled session whose recorded owner is this machine', { timeout: 90000 }, function () {
  this.hostTitle = setUp(os.hostname());
});

Given('a host-titled session with no recorded owner', { timeout: 90000 }, function () {
  this.hostTitle = setUp('');
});

When('the host-titled user resumes it on a terminal', { timeout: 90000 }, function () {
  const world = this.hostTitle;
  const result = spawnSync('python3', ['-I', '-c', runOnPseudoTerminal, relBinary, 'sessions', 'resume', world.id], { cwd: world.root, env: world.env, encoding: 'utf8', input: '', timeout: 60000 });
  world.output = `${result.stdout}${result.stderr}`;
  assert.strictEqual(result.status, 0, world.output);
});

function assertTitleHost(output, host) {
  const titles = [...output.matchAll(/\u001b\]2;([^\u0007]*)\u0007/g)].map((match) => match[1]);
  assert.strictEqual(titles.length, 1, `got titles ${JSON.stringify(titles)} in ${JSON.stringify(output)}, want one`);
  assert.ok(titles[0].endsWith(` · claude (${host})`), `got ${JSON.stringify(titles[0])}, want the host ${host}`);
}

Then('the resumed tab title names the host {string} and not this machine', function (host) {
  assert.notStrictEqual(host, os.hostname());
  assertTitleHost(this.hostTitle.output, host);
});

Then('the resumed tab title names this machine', function () {
  assertTitleHost(this.hostTitle.output, os.hostname());
});

function assertRan(world, where) {
  const ran = fs.existsSync(world.calls) ? fs.readFileSync(world.calls, 'utf8') : '';
  assert.strictEqual(ran, `${where}\n`, `got calls ${JSON.stringify(ran)}, want one ${where} run`);
}

Then('the host-titled session ran on the remote host', function () {
  assertRan(this.hostTitle, 'remote');
});

Then('the host-titled session ran on this machine', function () {
  assertRan(this.hostTitle, 'local');
});
