const { Given, When, Then, AfterAll, After } = require('@cucumber/cucumber');
const assert = require('node:assert/strict');
const crypto = require('node:crypto');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const { spawn, spawnSync } = require('node:child_process');

const remoteHost = 'farbox';
const timedRuns = 15;
let buildDir;

function buildRel() {
  if (!buildDir) {
    buildDir = fs.mkdtempSync(path.join(os.tmpdir(), 'rel-local-alias-bin-'));
    const built = spawnSync('go', ['build', '-o', path.join(buildDir, 'rel'), './cmd/rel'], { encoding: 'utf8' });
    assert.equal(built.status, 0, built.stderr);
  }
  return path.join(buildDir, 'rel');
}

AfterAll(function () {
  if (buildDir) fs.rmSync(buildDir, { recursive: true, force: true });
});

After(async function () {
  const world = this.localAlias;
  if (!world) return;
  if (world.daemon && world.daemon.exitCode === null) {
    const exited = new Promise((resolve) => world.daemon.once('exit', resolve));
    world.daemon.kill('SIGTERM');
    await exited;
  }
  fs.rmSync(world.root, { recursive: true, force: true, maxRetries: 10, retryDelay: 200 });
});

function machine(root, relBinary, name, hosts) {
  const dir = path.join(root, name);
  const home = path.join(dir, 'home');
  const bin = path.join(dir, 'bin');
  fs.mkdirSync(path.join(home, '.config', 'relajo'), { recursive: true });
  fs.mkdirSync(bin, { recursive: true });
  const configured = hosts.map((host) => `[hosts.${host}]\nssh = "bot@${host}"\n`).join('');
  fs.writeFileSync(path.join(home, '.config', 'relajo', 'config.toml'), `db = "${path.join(dir, 'relajo.db')}"\n${configured}`);
  fs.symlinkSync(relBinary, path.join(bin, 'rel'));
  return { dir, bin, env: { HOME: home, PATH: `${bin}:/usr/bin:/bin` } };
}

function rel(on, args) {
  return spawnSync(path.join(on.bin, 'rel'), args, { cwd: on.dir, env: on.env, encoding: 'utf8', input: '', timeout: 60000 });
}

function succeeds(on, args) {
  const result = rel(on, args);
  assert.equal(result.status, 0, `got exit ${result.status} from rel ${args.join(' ')}: ${result.stdout}${result.stderr}, want 0`);
  return result.stdout;
}

function addAliasedSession(on, name) {
  const id = crypto.randomUUID();
  const transcript = path.join(on.dir, `${id}.jsonl`);
  const line = { type: 'user', timestamp: new Date().toISOString(), message: { content: `repair ${id}` } };
  fs.writeFileSync(transcript, `${JSON.stringify(line)}\n`);
  succeeds(on, ['sessions', 'add', transcript, '--harness', 'claude', '--id', id]);
  succeeds(on, ['sessions', 'alias', 'set', name, id]);
  return id;
}

function sshCalls(world) {
  return fs.existsSync(world.log) ? fs.readFileSync(world.log, 'utf8') : '';
}

function aliasRefreshes(world) {
  return sshCalls(world).split('\n').filter((line) => line.includes('sessions export --aliases')).length;
}

Given('a local-alias workstation with a remote host that cannot reach it', { timeout: 600000 }, function () {
  const relBinary = buildRel();
  const root = fs.mkdtempSync(path.join(os.tmpdir(), 'rel-local-alias-'));
  const world = { root, log: path.join(root, 'ssh.log'), ids: {} };
  this.localAlias = world;
  world.local = machine(root, relBinary, 'workstation', [remoteHost]);
  world.remote = machine(root, relBinary, remoteHost, []);
  const onRemote = `cd "${world.remote.dir}" && HOME="${world.remote.env.HOME}" PATH="${world.remote.env.PATH}" sh -c "$*"`;
  fs.writeFileSync(path.join(world.local.bin, 'ssh'), `#!/bin/sh
echo "$*" >> "${world.log}"
while [ $# -gt 0 ]; do
  case "$1" in bot@*) break ;; esac
  shift
done
shift
case "$*" in
*"sessions export"*) out=$(${onRemote}) || exit $?
  printf '%s\\n' "$out" | sed 's/"host":"${os.hostname()}"/"host":"${remoteHost}"/g' ;;
*) ${onRemote} ;;
esac
`, { mode: 0o755 });
});

Given('the local-alias workstation has a session aliased {string}', { timeout: 90000 }, function (name) {
  this.localAlias.ids[name] = addAliasedSession(this.localAlias.local, name);
  fs.rmSync(this.localAlias.log, { force: true });
});

Given('the local-alias remote has a session aliased {string}', { timeout: 90000 }, function (name) {
  this.localAlias.ids[name] = addAliasedSession(this.localAlias.remote, name);
});

const operations = {
  resumes: (target) => ['sessions', 'resume', target, '--print'],
  shows: (target) => ['sessions', 'show', target],
  messages: (target) => ['message', 'send', target, `hello ${crypto.randomUUID()}`],
};

function fastestMilliseconds(on, args) {
  let fastest = Infinity;
  for (let run = 0; run < timedRuns; run += 1) {
    const started = process.hrtime.bigint();
    succeeds(on, args());
    fastest = Math.min(fastest, Number(process.hrtime.bigint() - started) / 1e6);
  }
  return fastest;
}

When('the local-alias workstation resumes, shows and messages {string}', { timeout: 300000 }, function (name) {
  const { local, ids } = this.localAlias;
  this.localAlias.overheads = Object.entries(operations).map(([operation, args]) => {
    const byAlias = fastestMilliseconds(local, () => args(name));
    const byID = fastestMilliseconds(local, () => args(ids[name]));
    return { operation, milliseconds: byAlias - byID };
  });
});

Then('the local-alias workstation made no alias refresh over SSH', function () {
  assert.equal(aliasRefreshes(this.localAlias), 0, `got ssh calls ${sshCalls(this.localAlias)}, want no alias refresh`);
});

Then('resolving the local alias added under 15 ms to each command', function () {
  for (const { operation, milliseconds } of this.localAlias.overheads) {
    assert.ok(milliseconds < 15, `got ${milliseconds.toFixed(1)} ms over the session id when it ${operation}, want under 15`);
  }
});

When('the local-alias workstation {word} the unknown alias {string}', { timeout: 90000 }, function (operation, name) {
  this.localAlias.output = succeeds(this.localAlias.local, operations[operation](name));
});

Then('the local-alias command reached the remote session {string}', { timeout: 90000 }, function (name) {
  const { ids, output, remote } = this.localAlias;
  assert.ok(aliasRefreshes(this.localAlias) > 0, `got ssh calls ${sshCalls(this.localAlias)}, want an alias refresh`);
  if (output.includes(ids[name])) return;
  const inbox = succeeds(remote, ['message', 'list', '--session', ids[name]]);
  assert.ok(inbox.includes('hello '), `got output ${output} and remote inbox ${inbox}, want session ${ids[name]}`);
});

When('the local-alias workstation runs the background daemon', function () {
  const { local } = this.localAlias;
  this.localAlias.daemon = spawn(path.join(local.bin, 'rel'), ['serve'], { cwd: local.dir, env: local.env, stdio: 'ignore' });
});

Then('the local-alias session list comes to show {string}', { timeout: 60000 }, async function (name) {
  const deadline = Date.now() + 30000;
  let listing = '';
  while (Date.now() < deadline) {
    listing = succeeds(this.localAlias.local, ['sessions', 'list']);
    if (listing.includes(`alias=${name}`)) return;
    await new Promise((resolve) => setTimeout(resolve, 100));
  }
  assert.fail(`got ${listing}, want alias=${name}`);
});
