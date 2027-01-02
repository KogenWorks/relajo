const { Given, When, Then, BeforeAll, AfterAll, After } = require('@cucumber/cucumber');
const assert = require('assert');
const crypto = require('crypto');
const fs = require('fs');
const os = require('os');
const path = require('path');
const { spawnSync } = require('child_process');

const prefix = 'cache-remote-hostnames: ';
const hostnames = { attic: 'attic-box.local', studio: 'studio-box.local' };
const destinations = { attic: 'bot@attic-ssh', studio: 'bot@studio-ssh' };
let buildDir;
let relBinary;

BeforeAll({ timeout: 600000 }, function () {
  buildDir = fs.mkdtempSync(path.join(os.tmpdir(), 'rel-hostname-cache-bin-'));
  relBinary = path.join(buildDir, 'rel');
  const built = spawnSync('go', ['build', '-o', relBinary, './cmd/rel'], { encoding: 'utf8' });
  assert.strictEqual(built.status, 0, built.stderr);
});

AfterAll(function () {
  fs.rmSync(buildDir, { recursive: true, force: true });
});

After(function () {
  if (this.hostnameCache) fs.rmSync(this.hostnameCache.root, { recursive: true, force: true, maxRetries: 10, retryDelay: 100 });
});

function rel(world, args, input) {
  const result = spawnSync(relBinary, args, { cwd: world.root, env: world.env, encoding: 'utf8', input, timeout: 40000 });
  assert.strictEqual(result.status, 0, `got exit ${result.status} from rel ${args.join(' ')}: ${result.stdout}${result.stderr}, want 0`);
  return result.stdout;
}

function fakeHost(alias) {
  return `  ${destinations[alias]})
    case "$*" in
      hostname) echo ${hostnames[alias]} ;;
      "rel sessions export"*) echo '[]' ;;
      "rel sessions import"*) cat > /dev/null; echo imported ;;
      "rel sessions show"*) echo 'shown by ${alias}' ;;
      "rel --jsonl fleet --local"*) echo '{"type":"host","name":"${hostnames[alias]}","location":"local","reachable":true,"capabilities":[]}' ;;
      *) exit 1 ;;
    esac ;;`;
}

Given(prefix + 'configured hosts {string} and {string} with unrelated SSH names', function (first, second) {
  const root = fs.mkdtempSync(path.join(os.tmpdir(), 'rel-hostname-cache-'));
  const world = { root, sshLog: path.join(root, 'ssh.log'), id: crypto.randomUUID() };
  this.hostnameCache = world;
  const home = path.join(root, 'home');
  const bin = path.join(root, 'bin');
  fs.mkdirSync(path.join(home, '.config', 'relajo'), { recursive: true });
  fs.mkdirSync(bin);
  const config = [first, second].map((alias) => `[hosts.${alias}]\nssh = "${destinations[alias]}"\n`).join('');
  fs.writeFileSync(path.join(home, '.config', 'relajo', 'config.toml'), `db = "${path.join(root, 'relajo.db')}"\n${config}`);
  fs.writeFileSync(path.join(bin, 'ssh'), `#!/bin/sh
while [ $# -gt 0 ]; do
  case "$1" in
    -t) shift ;;
    -o) shift 2 ;;
    *) break ;;
  esac
done
destination=$1
shift
printf '%s %s\\n' "$destination" "$*" >> "${world.sshLog}"
case "$destination" in
${[first, second].map(fakeHost).join('\n')}
  *) exit 255 ;;
esac
`, { mode: 0o755 });
  world.env = { HOME: home, PATH: `${bin}:/usr/bin:/bin:/usr/sbin:/sbin`, TMUX_TMPDIR: root };
});

function recordSession(world, host) {
  rel(world, ['sessions', 'import'], JSON.stringify([{ id: world.id, namespace: 'default', harness: 'claude', host, cwd: world.root }]));
}

Given(prefix + 'a session recorded on the hostname of {string}', function (alias) {
  recordSession(this.hostnameCache, hostnames[alias]);
});

Given(prefix + 'a session recorded on the SSH destination hostname of {string}', function (alias) {
  recordSession(this.hostnameCache, destinations[alias].split('@')[1]);
});

Given(prefix + 'the user has run {string}', { timeout: 60000 }, function (command) {
  rel(this.hostnameCache, command.split(' '));
});

function runLogged(world, args) {
  fs.rmSync(world.sshLog, { force: true });
  world.output = rel(world, args);
  world.calls = fs.existsSync(world.sshLog) ? fs.readFileSync(world.sshLog, 'utf8').split('\n').filter(Boolean) : [];
}

When(prefix + 'the user shows the session', { timeout: 60000 }, function () {
  runLogged(this.hostnameCache, ['sessions', 'show', this.hostnameCache.id]);
});

When(prefix + 'the user resumes the session in print mode', { timeout: 60000 }, function () {
  runLogged(this.hostnameCache, ['sessions', 'resume', this.hostnameCache.id, '--print']);
});

Then(prefix + 'the session is shown by {string} with no other SSH call', function (alias) {
  const { output, calls, id } = this.hostnameCache;
  assert.strictEqual(output, `shown by ${alias}\n`);
  assert.deepStrictEqual(calls, [`${destinations[alias]} rel sessions show ${id}`], `got ssh calls ${JSON.stringify(calls)}, want only the show on ${alias}`);
});

Then(prefix + 'the resume command targets {string} with no other SSH call', function (alias) {
  const { output, calls } = this.hostnameCache;
  assert.ok(output.includes(destinations[alias]), `got ${output}, want ${destinations[alias]}`);
  assert.deepStrictEqual(calls, [], `got ssh calls ${JSON.stringify(calls)}, want none`);
});

Then(prefix + 'both hosts were asked for their hostname', function () {
  const asked = this.hostnameCache.calls.filter((call) => call.endsWith(' hostname'));
  assert.deepStrictEqual(asked, [`${destinations.attic} hostname`, `${destinations.studio} hostname`], `got ${JSON.stringify(asked)}, want both hosts asked`);
});
