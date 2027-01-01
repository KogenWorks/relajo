const { Given, When, Then, BeforeAll, AfterAll, After } = require('@cucumber/cucumber');
const assert = require('assert');
const crypto = require('crypto');
const fs = require('fs');
const os = require('os');
const path = require('path');
const { spawnSync } = require('child_process');

const tags = '@resume-remote-sessions-over-ssh';
let buildDir;
let relBinary;

BeforeAll({ timeout: 600000 }, function () {
  buildDir = fs.mkdtempSync(path.join(os.tmpdir(), 'rel-remote-resume-bin-'));
  relBinary = path.join(buildDir, 'rel');
  const built = spawnSync('go', ['build', '-o', relBinary, './cmd/rel'], { encoding: 'utf8' });
  assert.strictEqual(built.status, 0, built.stderr);
});

AfterAll(function () {
  fs.rmSync(buildDir, { recursive: true, force: true });
});

After({ tags }, function () {
  if (this.remoteResume) fs.rmSync(this.remoteResume.root, { recursive: true, force: true, maxRetries: 10, retryDelay: 100 });
});

function script(file, body) {
  fs.writeFileSync(file, `#!/bin/sh\n${body}\n`, { mode: 0o755 });
}

function setUp(harness) {
  const root = fs.mkdtempSync(path.join(os.tmpdir(), 'rel-remote-resume-'));
  const world = {
    root,
    harness,
    home: path.join(root, 'home'),
    bin: path.join(root, 'bin'),
    remoteHome: path.join(root, 'remote-home'),
    remoteBin: path.join(root, 'remote-bin'),
    cwd: path.join(root, 'project dir'),
    calls: path.join(root, 'calls.log'),
    id: crypto.randomUUID(),
  };
  for (const dir of [world.home, world.bin, world.remoteHome, world.remoteBin, world.cwd]) fs.mkdirSync(dir);
  fs.mkdirSync(path.join(world.home, '.config', 'relajo'), { recursive: true });
  fs.writeFileSync(path.join(world.home, '.config', 'relajo', 'config.toml'), `db = "${path.join(root, 'relajo.db')}"\n[hosts.studio]\nssh = "bot@studio"\n`);
  script(path.join(world.bin, harness), `echo "local $*" >> "${world.calls}"`);
  script(path.join(world.remoteBin, harness), `echo "remote $(pwd -P) $*" >> "${world.calls}"`);
  script(path.join(world.remoteHome, 'login-shell'), `[ "$1" = "-lic" ] || exit 64\nPATH="${world.remoteBin}:/usr/bin:/bin"\nexport PATH\nexec /bin/sh -c "$2"`);
  script(path.join(world.bin, 'ssh'), `tty=
while [ $# -gt 0 ]; do
  case "$1" in
    -t) tty=1 ;;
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
  *) [ -n "$tty" ] || exit 65
     cd "${world.remoteHome}" && HOME="${world.remoteHome}" SHELL="${world.remoteHome}/login-shell" exec /bin/sh -c "$*" ;;
esac`);
  return world;
}

function env(world) {
  return { HOME: world.home, PATH: `${world.bin}:/usr/bin:/bin:/usr/sbin:/sbin` };
}

function rel(world, args, input = '') {
  return spawnSync(relBinary, args, { cwd: world.root, env: env(world), encoding: 'utf8', input, timeout: 40000 });
}

function ok(world, args, input) {
  const result = rel(world, args, input);
  assert.strictEqual(result.status, 0, `got exit ${result.status} from rel ${args.join(' ')}: ${result.stdout}${result.stderr}, want 0`);
  return result.stdout;
}

function addAliasedSession(world, host) {
  const row = { id: world.id, namespace: 'default', harness: world.harness, host, cwd: world.cwd };
  ok(world, ['sessions', 'import'], JSON.stringify([row]));
  ok(world, ['sessions', 'alias', 'set', 'outreach', world.id]);
}

function calls(world) {
  return fs.existsSync(world.calls) ? fs.readFileSync(world.calls, 'utf8').trim().split('\n') : [];
}

Given(/^an aliased (claude|codex|agy) session owned by the remote host recorded as "([^"]*)"$/, { timeout: 90000 }, function (harness, host) {
  this.remoteResume = setUp(harness);
  addAliasedSession(this.remoteResume, host);
});

Given(/^an aliased (claude|codex|agy) session owned by this machine$/, { timeout: 90000 }, function (harness) {
  this.remoteResume = setUp(harness);
  addAliasedSession(this.remoteResume, os.hostname());
});

When('I print the resume command for that alias', { timeout: 60000 }, function () {
  this.remoteResume.printed = ok(this.remoteResume, ['sessions', 'resume', 'outreach', '--print']).trim();
});

When('I resume that alias', { timeout: 60000 }, function () {
  ok(this.remoteResume, ['sessions', 'resume', 'outreach']);
});

Then('the printed command is ssh -t to the remote host running {string} in a login shell', function (resume) {
  const { printed, id } = this.remoteResume;
  assert.match(printed, /^ssh -t '?bot@studio'? /, `got ${printed}, want ssh -t bot@studio`);
  assert.ok(printed.includes('-lic'), `got ${printed}, want a login shell`);
  assert.ok(printed.includes(`${resume} ${id}`), `got ${printed}, want ${resume} ${id}`);
  assert.deepStrictEqual(calls(this.remoteResume), [], 'got a harness run from --print, want none');
});

Then('running that printed command resumes the session on the remote host', function () {
  const world = this.remoteResume;
  const run = spawnSync('/bin/sh', ['-c', world.printed], { env: env(world), encoding: 'utf8', timeout: 40000 });
  assert.strictEqual(run.status, 0, run.stdout + run.stderr);
  assertResumedRemotely(world);
});

Then('the session was resumed on the remote host and not on this machine', function () {
  assertResumedRemotely(this.remoteResume);
});

function assertResumedRemotely(world) {
  const made = calls(world);
  assert.strictEqual(made.length, 1, `got calls ${JSON.stringify(made)}, want one`);
  const prefix = `remote ${fs.realpathSync(world.cwd)} `;
  assert.ok(made[0].startsWith(prefix) && made[0].endsWith(world.id), `got ${made[0]}, want ${prefix}... ${world.id}`);
}

Then('the printed command is the local {string}', function (resume) {
  const { printed, id } = this.remoteResume;
  assert.strictEqual(printed, `${resume} ${id}`);
});
