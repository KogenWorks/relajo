const { Given, When, Then, After } = require('@cucumber/cucumber');
const assert = require('node:assert/strict');
const crypto = require('node:crypto');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const { spawnSync } = require('node:child_process');

After(function () {
  if (this.cachedAliases) fs.rmSync(this.cachedAliases.root, { recursive: true, force: true, maxRetries: 10, retryDelay: 200 });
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
  return { dir, env: { HOME: home, PATH: `${bin}:/usr/bin:/bin` }, bin };
}

function run(on, args, input) {
  const result = spawnSync(path.join(on.bin, 'rel'), args, { cwd: on.dir, env: on.env, input, encoding: 'utf8', timeout: 60000 });
  assert.equal(result.status, 0, `got exit ${result.status} from rel ${args.join(' ')}: ${result.stdout}${result.stderr}, want 0`);
  return result.stdout;
}

function sessionsTool(on, args) {
  const request = { jsonrpc: '2.0', id: 1, method: 'tools/call', params: { name: 'relajo_sessions', arguments: args } };
  const reply = JSON.parse(run(on, ['mcp'], `${JSON.stringify(request)}\n`).trim());
  assert.ok(reply.result && !reply.result.isError, `got ${JSON.stringify(reply)}, want a tool result`);
  return reply.result.content[0].text;
}

function addAliasedSession(on, name) {
  const id = crypto.randomUUID();
  const transcript = path.join(on.dir, `${id}.jsonl`);
  const line = { type: 'user', timestamp: new Date().toISOString(), message: { content: `repair ${id}` } };
  fs.writeFileSync(transcript, `${JSON.stringify(line)}\n`);
  run(on, ['sessions', 'add', transcript, '--harness', 'claude', '--id', id]);
  run(on, ['sessions', 'alias', 'set', name, id]);
}

function sshLog(world) {
  return fs.existsSync(world.log) ? fs.readFileSync(world.log, 'utf8') : '';
}

Given('a cached-alias workstation whose remote {string} has no route back', { timeout: 600000 }, function (remoteName) {
  const root = fs.mkdtempSync(path.join(os.tmpdir(), 'rel-cached-alias-'));
  this.cachedAliases = { root, log: path.join(root, 'ssh.log') };
  const relBinary = path.join(root, 'rel');
  const built = spawnSync('go', ['build', '-o', relBinary, './cmd/rel'], { encoding: 'utf8' });
  assert.equal(built.status, 0, built.stderr);
  const local = machine(root, relBinary, 'workstation', [remoteName]);
  const remote = machine(root, relBinary, remoteName, []);
  const onRemote = `cd "${remote.dir}" && HOME="${remote.env.HOME}" PATH="${remote.env.PATH}" sh -c "$*"`;
  fs.writeFileSync(path.join(local.bin, 'ssh'), `#!/bin/sh
echo "$*" >> "${this.cachedAliases.log}"
while [ $# -gt 0 ]; do
  case "$1" in bot@*) break ;; esac
  shift
done
shift
case "$*" in
*"sessions export"*) out=$(${onRemote}) || exit $?
  printf '%s\\n' "$out" | sed 's/"host":"${os.hostname()}"/"host":"${remoteName}"/g' ;;
*) ${onRemote} ;;
esac
`, { mode: 0o755 });
  Object.assign(this.cachedAliases, { local, remote });
});

Given('the cached-alias workstation has a session aliased {string}', { timeout: 90000 }, function (name) {
  addAliasedSession(this.cachedAliases.local, name);
  fs.rmSync(this.cachedAliases.log, { force: true });
});

Given('{string} has a session aliased {string} for the cached-alias workstation', { timeout: 90000 }, function (remoteName, name) {
  addAliasedSession(this.cachedAliases.remote, name);
});

When('the cached-alias workstation lists sessions with the CLI, by parent {string}, and with relajo_sessions', { timeout: 90000 }, function (name) {
  const { local } = this.cachedAliases;
  this.cachedAliases.listings = [run(local, ['sessions', 'list']), sessionsTool(local, {})];
  run(local, ['sessions', 'list', '--parent', name]);
});

When('the cached-alias workstation runs sessions list', { timeout: 90000 }, function () {
  this.cachedAliases.listing = run(this.cachedAliases.local, ['sessions', 'list']);
});

When('the cached-alias workstation runs sessions list with --refresh', { timeout: 90000 }, function () {
  this.cachedAliases.listing = run(this.cachedAliases.local, ['sessions', 'list', '--refresh']);
});

When('the cached-alias workstation calls relajo_sessions', { timeout: 90000 }, function () {
  this.cachedAliases.listing = sessionsTool(this.cachedAliases.local, {});
});

When('the cached-alias workstation calls relajo_sessions with refresh', { timeout: 90000 }, function () {
  this.cachedAliases.listing = sessionsTool(this.cachedAliases.local, { refresh: true });
});

Then('the CLI list and relajo_sessions show the alias {string}', function (name) {
  for (const listing of this.cachedAliases.listings) assert.ok(listing.includes(`alias=${name}`), `got ${listing}, want alias=${name}`);
});

Then('the listing shows the alias {string}', function (name) {
  const { listing } = this.cachedAliases;
  assert.ok(listing.includes(`alias=${name}`), `got ${listing}, want alias=${name}`);
});

Then('the listing does not show the alias {string}', function (name) {
  const { listing } = this.cachedAliases;
  assert.ok(!listing.includes(`alias=${name}`), `got ${listing}, want no alias=${name}`);
});

Then('the cached-alias workstation opened no SSH connection', function () {
  assert.equal(sshLog(this.cachedAliases), '', `got ssh calls ${sshLog(this.cachedAliases)}, want none`);
});

Then('the cached-alias workstation contacted {string}', function (remoteName) {
  const calls = sshLog(this.cachedAliases);
  assert.ok(calls.includes(`bot@${remoteName}`), `got ssh calls ${calls}, want one to bot@${remoteName}`);
});
