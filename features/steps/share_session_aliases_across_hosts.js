const { Given, When, Then, BeforeAll, AfterAll, After } = require('@cucumber/cucumber');
const assert = require('assert');
const crypto = require('crypto');
const fs = require('fs');
const os = require('os');
const path = require('path');
const { spawnSync } = require('child_process');

let buildDir;
let relBinary;

BeforeAll({ timeout: 600000 }, function () {
  buildDir = fs.mkdtempSync(path.join(os.tmpdir(), 'rel-shared-alias-bin-'));
  relBinary = path.join(buildDir, 'rel');
  const built = spawnSync('go', ['build', '-o', relBinary, './cmd/rel'], { encoding: 'utf8' });
  assert.strictEqual(built.status, 0, built.stderr);
});

AfterAll(function () {
  fs.rmSync(buildDir, { recursive: true, force: true });
});

After(function () {
  if (this.sharedAliases) fs.rmSync(this.sharedAliases.root, { recursive: true, force: true, maxRetries: 10, retryDelay: 200 });
});

const workstation = 'workstation';

function machine(root, name, peers) {
  const home = path.join(root, name, 'home');
  const bin = path.join(root, name, 'bin');
  fs.mkdirSync(path.join(home, '.config', 'relajo'), { recursive: true });
  fs.mkdirSync(bin, { recursive: true });
  const hosts = peers.map((peer) => `[hosts.${peer}]\nssh = "bot@${peer}"\n`).join('');
  fs.writeFileSync(path.join(home, '.config', 'relajo', 'config.toml'), `db = "${path.join(root, name, 'relajo.db')}"\n${hosts}`);
  fs.symlinkSync(relBinary, path.join(bin, 'rel'));
  const env = { HOME: home, PATH: `${bin}:/usr/bin:/bin:/usr/sbin:/sbin` };
  return { name, home, bin, env, peers, dir: path.join(root, name) };
}

function stubSSH(root, on, machines) {
  const hostname = os.hostname();
  const branches = on.peers.map((peer) => {
    const other = machines[peer];
    const remote = `cd "${other.dir}" && HOME="${other.home}" PATH="${other.env.PATH}" sh -c "$*"`;
    return `bot@${peer})
  shift
  case "$*" in
  *"sessions export"*) out=$(${remote}) || exit $?
    printf '%s\\n' "$out" | sed 's/"host":"${hostname}"/"host":"${peer}"/g' ;;
  *"sessions import"*) sed 's/"host":"${hostname}"/"host":"${on.name}"/g' | { ${remote}; } ;;
  *) ${remote} ;;
  esac ;;`;
  });
  fs.writeFileSync(path.join(on.bin, 'ssh'), `#!/bin/sh
echo "$*" >> "${path.join(root, 'ssh.log')}"
while [ $# -gt 0 ]; do
  case "$1" in bot@*) break ;; esac
  shift
done
case "$1" in
${branches.join('\n')}
*) exit 255 ;;
esac
`, { mode: 0o755 });
}

function setUp(world, topology) {
  const root = fs.mkdtempSync(path.join(os.tmpdir(), 'rel-shared-alias-'));
  const machines = Object.fromEntries(Object.entries(topology).map(([name, peers]) => [name, machine(root, name, peers)]));
  for (const on of Object.values(machines)) stubSSH(root, on, machines);
  world.sharedAliases = { root, machines, named: {} };
}

function rel(on, args) {
  return spawnSync(relBinary, args, { cwd: on.dir, env: on.env, encoding: 'utf8', timeout: 60000 });
}

function ok(on, args) {
  const result = rel(on, args);
  assert.strictEqual(result.status, 0, `got exit ${result.status} from rel ${args.join(' ')} on ${on.name}: ${result.stdout}${result.stderr}, want 0`);
  return result.stdout;
}

function addSession(on) {
  const id = crypto.randomUUID();
  const transcript = path.join(on.dir, `${id}.jsonl`);
  const line = { type: 'user', timestamp: new Date().toISOString(), message: { content: `repair ${id}` } };
  fs.writeFileSync(transcript, JSON.stringify(line) + '\n');
  ok(on, ['sessions', 'add', transcript, '--harness', 'claude', '--id', id]);
  return id;
}

function assign(world, on, name) {
  const id = addSession(on);
  ok(on, ['sessions', 'alias', 'set', name, id]);
  world.sharedAliases.named[name] = { id, owner: on };
}

function listed(on, name) {
  const lines = ok(on, ['sessions', 'list']).split('\n');
  return lines.filter((line) => (/ alias=(\S+)/.exec(line)?.[1].split(',') ?? []).includes(name)).map((line) => line.split(':')[0]);
}

function assertListedAndMessaged(world, on, name) {
  const { id, owner } = world.sharedAliases.named[name];
  assert.deepStrictEqual(listed(on, name), [id], `got ${listed(on, name)} listed as ${name} on ${on.name}, want ${id}`);
  const text = `hello ${crypto.randomUUID()}`;
  ok(on, ['message', 'send', name, text]);
  const inbox = ok(owner, ['message', 'list', '--session', id]);
  assert.ok(inbox.includes(text), `got ${inbox} on ${owner.name}, want ${text}`);
}

function assertUnknown(on, name) {
  assert.deepStrictEqual(listed(on, name), []);
  const result = rel(on, ['message', 'send', name, 'anyone']);
  assert.notStrictEqual(result.status, 0, `got success messaging ${name}: ${result.stdout}`);
  assert.match(result.stdout, new RegExp(`unknown alias "${name}"`));
}

function host(world, name) {
  return world.sharedAliases.machines[name];
}

Given('a workstation and a host {string} that are configured as each other\'s remote', function (other) {
  setUp(this, { [workstation]: [other], [other]: [workstation] });
});

Given('a workstation that configures {string} while {string} configures no host', function (other, same) {
  setUp(this, { [workstation]: [other], [same]: [] });
});

Given('a workstation with no remote hosts', function () {
  setUp(this, { [workstation]: [] });
});

When('the workstation creates the alias {string} for one of its sessions', { timeout: 90000 }, function (name) {
  assign(this, host(this, workstation), name);
});

When('{string} creates the alias {string} for one of its sessions', { timeout: 90000 }, function (other, name) {
  assign(this, host(this, other), name);
});

When('the workstation moves {string} to another of its sessions', { timeout: 90000 }, function (name) {
  assign(this, host(this, workstation), name);
});

When('{string} moves {string} to another of its sessions', { timeout: 90000 }, function (other, name) {
  assign(this, host(this, other), name);
});

When('the workstation removes {string}', { timeout: 90000 }, function (name) {
  ok(host(this, workstation), ['sessions', 'alias', 'clear', name]);
});

When('{string} removes {string}', { timeout: 90000 }, function (other, name) {
  ok(host(this, other), ['sessions', 'alias', 'clear', name]);
});

Then('the workstation lists {string} and a message it sends to {string} reaches that session', { timeout: 90000 }, function (name, same) {
  assert.strictEqual(same, name);
  assertListedAndMessaged(this, host(this, workstation), name);
});

Then('{string} lists {string} and a message it sends to {string} reaches that session', { timeout: 90000 }, function (other, name, same) {
  assert.strictEqual(same, name);
  assertListedAndMessaged(this, host(this, other), name);
});

Then('{string} lists {string} for that session', { timeout: 90000 }, function (other, name) {
  assert.deepStrictEqual(listed(host(this, other), name), [this.sharedAliases.named[name].id]);
});

Then('the workstation no longer knows {string}', { timeout: 90000 }, function (name) {
  assertUnknown(host(this, workstation), name);
});

Then('{string} no longer knows {string}', { timeout: 90000 }, function (other, name) {
  assertUnknown(host(this, other), name);
});

Then('no other host was contacted', function () {
  const log = path.join(this.sharedAliases.root, 'ssh.log');
  assert.ok(!fs.existsSync(log), `got ssh calls, want none`);
});
