const { Given, When, Then, After, BeforeAll, AfterAll } = require('@cucumber/cucumber');
const assert = require('assert');
const fs = require('fs');
const os = require('os');
const path = require('path');
const { spawn, spawnSync } = require('child_process');

const orchestrator = '11111111-1111-4111-8111-111111111111';

let buildDir;
let relBinary;

BeforeAll({ timeout: 600000 }, function () {
  buildDir = fs.mkdtempSync(path.join(os.tmpdir(), 'rel-fleet-bin-'));
  relBinary = path.join(buildDir, 'rel');
  const built = spawnSync('go', ['build', '-o', relBinary, './cmd/rel'], { encoding: 'utf8' });
  assert.strictEqual(built.status, 0, built.stderr);
});

AfterAll(function () {
  fs.rmSync(buildDir, { recursive: true, force: true });
});

After({ timeout: 60000 }, async function () {
  const world = this.fleet;
  if (!world) return;
  for (const id of [world.queued, world.running]) if (id) rel(world.local, ['job', 'stop', id]);
  if (world.service && world.service.exitCode === null) {
    const closed = new Promise((resolve) => world.service.on('close', resolve));
    world.service.kill('SIGTERM');
    await closed;
  }
  fs.writeFileSync(path.join(world.root, 'release'), '');
  fs.rmSync(world.root, { recursive: true, force: true, maxRetries: 10, retryDelay: 200 });
});

function machine(root, name, config) {
  const dir = path.join(root, name);
  const home = path.join(dir, 'home');
  const bin = path.join(dir, 'bin');
  fs.mkdirSync(path.join(home, '.config', 'relajo'), { recursive: true });
  fs.mkdirSync(bin, { recursive: true });
  fs.writeFileSync(path.join(home, '.config', 'relajo', 'config.toml'), `db = "${path.join(dir, 'relajo.db')}"\n${config}`);
  fs.symlinkSync(relBinary, path.join(bin, 'rel'));
  return { dir, home, bin, env: { HOME: home, PATH: `${bin}:/usr/bin:/bin` } };
}

function rel(on, args, input = '') {
  return spawnSync(relBinary, args, { cwd: on.dir, env: on.env, encoding: 'utf8', input, timeout: 40000 });
}

function ok(on, args) {
  const result = rel(on, args);
  assert.strictEqual(result.status, 0, `rel ${args.join(' ')}: ${result.stdout}${result.stderr}`);
  return result.stdout;
}

function rpc(on, method, params) {
  const result = rel(on, ['mcp'], `${JSON.stringify({ jsonrpc: '2.0', id: 1, method, params })}\n`);
  assert.strictEqual(result.status, 0, result.stderr);
  const reply = JSON.parse(result.stdout.trim());
  assert.ok(reply.result, JSON.stringify(reply.error));
  return reply.result;
}

function tool(on, name, args) {
  const result = rpc(on, 'tools/call', { name, arguments: args });
  assert.ok(!result.isError, result.content[0].text);
  return result.content[0].text;
}

async function until(what, check) {
  const deadline = Date.now() + 20000;
  while (!check()) {
    assert.ok(Date.now() < deadline, `timed out waiting for ${what()}`);
    await new Promise((resolve) => setTimeout(resolve, 100));
  }
}

function jobLine(world, id) {
  return ok(world.local, ['job', 'list']).split('\n').find((line) => line.startsWith(`${id}:`)) || '';
}

Given('a fleet with a remote host, seeded meters and a running and a queued worker', { timeout: 90000 }, async function () {
  const root = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), 'rel-fleet-')));
  const local = machine(root, 'local', [
    '[tiers.cheap]\nharness = "claude"\nmodel = "stub-claude-model"\neffort = "medium"\n',
    '[tiers.deep]\nharness = "codex"\nmodel = "stub-codex-model"\neffort = "high"\n',
    '[hosts.farbox]\nssh = "bot@farbox"\ncapabilities = ["ollama"]\n',
  ].join(''));
  const remote = machine(root, 'remote', '');
  const world = { root, local, remote };
  this.fleet = world;

  fs.writeFileSync(path.join(local.bin, 'ssh'), `#!/bin/sh
case "$*" in *" -O "*) exit 1 ;; esac
while [ "$1" = "-o" ]; do shift 2; done
[ "$1" = "bot@farbox" ] || exit 255
shift
cd "${remote.dir}" && HOME="${remote.home}" PATH="${remote.env.PATH}" exec sh -c "$*"
`, { mode: 0o755 });
  fs.writeFileSync(path.join(local.bin, 'claude'), `#!/bin/sh
while [ ! -f "${root}/release" ] && [ -d "${root}" ]; do sleep 0.1; done
echo '{"type":"result","result":"claude answer"}'
`, { mode: 0o755 });

  const rollout = path.join(local.home, '.codex', 'sessions');
  fs.mkdirSync(rollout, { recursive: true });
  fs.writeFileSync(path.join(rollout, 'rollout.jsonl'), `${JSON.stringify({
    timestamp: new Date().toISOString(),
    rate_limits: { primary: { used_percent: 30, window_minutes: 300, resets_at: Math.floor(Date.now() / 1000) + 3600 } },
  })}\n`);

  ok(local, ['capability', 'add', 'claude', '--max', '1']);
  ok(remote, ['capability', 'add', 'ollama', '--max', '3']);
  const transcript = path.join(local.dir, 'orchestrator.jsonl');
  fs.writeFileSync(transcript, `${JSON.stringify({ type: 'user', timestamp: new Date().toISOString(), message: { content: 'coordinate the release' } })}\n`);
  ok(local, ['sessions', 'add', transcript, '--harness', 'claude', '--id', orchestrator]);

  world.service = spawn(relBinary, ['serve'], { cwd: local.dir, env: local.env, stdio: 'ignore' });
  const add = () => ok(local, ['job', 'add', '--capability', 'claude', '--tier', 'cheap', '--parent', orchestrator, '--', path.join(local.bin, 'claude')]).trim();
  world.running = add();
  await until(() => jobLine(world, world.running), () => jobLine(world, world.running).includes('status=running'));
  world.queued = add();
  await until(() => jobLine(world, world.queued), () => /status=queued .*reason="[^"]+"/.test(jobLine(world, world.queued)));
  world.remoteJob = ok(local, ['job', 'add', '--capability', 'ollama', '--tier', 'cheap', '--parent', orchestrator, '--', 'true']).trim();
  await until(() => ok(local, ['meter', 'list']), () => ok(local, ['meter', 'list']).includes('remaining=0.70'));
});

Given('the fleet remote host refuses ssh', function () {
  fs.writeFileSync(path.join(this.fleet.local.bin, 'ssh'), '#!/bin/sh\necho "connection refused" >&2\nexit 255\n', { mode: 0o755 });
});

When('I run the fleet command as text and as JSON Lines', { timeout: 90000 }, function () {
  const world = this.fleet;
  world.text = ok(world.local, ['fleet']);
  world.records = ok(world.local, ['fleet', '--jsonl']).trim().split('\n').map((line) => JSON.parse(line));
});

function lineWith(text, ...parts) {
  const line = text.split('\n').find((candidate) => parts.every((part) => candidate.includes(part)));
  assert.ok(line !== undefined, `no line with ${parts.join(' and ')} in:\n${text}`);
  return line;
}

function record(world, type, key, value) {
  const found = world.records.find((entry) => entry.type === type && entry[key] === value);
  assert.ok(found, `no ${type} record with ${key}=${value} in ${JSON.stringify(world.records)}`);
  return found;
}

function assertTree(world, text) {
  const session = lineWith(text, `session ${orchestrator}`, 'role=orchestrator');
  for (const [id, status] of [[world.running, 'running'], [world.queued, 'queued']]) {
    const line = lineWith(text, `job ${id}`, 'role=worker', 'host=', 'tier=cheap', 'model=stub-claude-model', 'capability=claude', `status=${status}`, 'age=');
    assert.ok(line.search(/\S/) > session.search(/\S/), text);
    assert.ok(text.indexOf(line) > text.indexOf(session), text);
  }
  lineWith(text, `job ${world.queued}`, 'reason="', 'claude');
}

Then('both outputs show the hosts, slot counts, tier meters and the parent-to-child tree with the wait reason', function () {
  const world = this.fleet;
  lineWith(world.text, 'local reachable');
  lineWith(world.text, 'farbox remote reachable');
  lineWith(world.text, 'capability claude used=1 max=1');
  lineWith(world.text, 'capability ollama used=0 max=3');
  lineWith(world.text, 'cheap harness=claude model=stub-claude-model effort=medium capability=claude');
  lineWith(world.text, 'deep harness=codex model=stub-codex-model effort=high capability=codex');
  lineWith(world.text, 'account=codex', 'remaining=0.70');
  lineWith(world.text, 'account=claude', 'remaining=unknown');
  assertTree(world, world.text);
  lineWith(world.text, `job ${world.remoteJob}`, 'host=farbox', 'capability=ollama', 'status=queued');

  assert.strictEqual(record(world, 'job', 'id', world.remoteJob).parent, orchestrator);
  assert.strictEqual(record(world, 'host', 'location', 'local').reachable, true);
  assert.deepStrictEqual(record(world, 'host', 'location', 'local').capabilities.find((entry) => entry.name === 'claude'), { name: 'claude', used: 1, max: 1 });
  assert.deepStrictEqual(record(world, 'host', 'name', 'farbox').capabilities, [{ name: 'ollama', used: 0, max: 3 }]);
  assert.ok(Math.abs(record(world, 'tier', 'name', 'deep').meters[0].remaining - 0.7) < 0.001);
  assert.strictEqual(record(world, 'session', 'id', orchestrator).role, 'orchestrator');
  for (const id of [world.running, world.queued]) assert.strictEqual(record(world, 'job', 'id', id).parent, orchestrator);
  assert.ok(record(world, 'job', 'id', world.queued).wait_reason.includes('claude'));
});

Then('the remote host is reported unreachable and the local state is still shown', function () {
  const world = this.fleet;
  lineWith(world.text, 'farbox remote unreachable', 'connection refused');
  lineWith(world.text, 'capability claude used=1 max=1');
  assertTree(world, world.text);
  assert.strictEqual(record(world, 'host', 'name', 'farbox').reachable, false);
  assert.strictEqual(record(world, 'host', 'location', 'local').reachable, true);
  assert.strictEqual(record(world, 'job', 'id', world.queued).parent, orchestrator);
});

When('an agent initializes the tool server and calls the fleet tool', { timeout: 90000 }, function () {
  const world = this.fleet;
  world.instructions = rpc(world.local, 'initialize', {}).instructions;
  world.tools = rpc(world.local, 'tools/list', {}).tools.map((entry) => entry.name);
  world.text = tool(world.local, 'relajo_fleet', {});
});

Then('the summary covers hosts, capabilities, tiers, meters and the tree and the guidance names the tool', function () {
  const world = this.fleet;
  assert.ok(world.instructions.includes('relajo_fleet'), world.instructions);
  assert.ok(world.tools.includes('relajo_fleet'), world.tools.join(' '));
  lineWith(world.text, 'farbox remote reachable');
  lineWith(world.text, 'capability claude used=1 max=1');
  lineWith(world.text, 'capability ollama used=0 max=3');
  lineWith(world.text, 'deep harness=codex');
  lineWith(world.text, 'account=codex', 'remaining=0.70');
  assertTree(world, world.text);
});

Then('the host list and capability list show the fleet as text and as JSON Lines', { timeout: 90000 }, function () {
  const { local } = this.fleet;
  const hosts = ok(local, ['host', 'list']);
  lineWith(hosts, 'location=local reachable=true', 'claude');
  lineWith(hosts, 'host:farbox', 'location=remote reachable=true', 'ollama');
  const capabilities = ok(local, ['capability', 'list']);
  lineWith(capabilities, ':claude:', 'used=1 max=1');
  lineWith(capabilities, 'capability:farbox:ollama', 'used=0 max=3');
  const findings = (args) => ok(local, args).trim().split('\n').map((line) => JSON.parse(line));
  assert.ok(findings(['host', 'list', '--jsonl']).some((entry) => entry.path === 'host:farbox' && entry.message.includes('reachable=true')));
  assert.ok(findings(['capability', 'list', '--jsonl']).some((entry) => entry.path === 'capability:farbox:ollama' && entry.message.includes('used=0 max=3')));
});

Then('the worker commands and tools still report, message, stop and wait for the workers', { timeout: 90000 }, function () {
  const world = this.fleet;
  const { local, running, queued } = world;
  assert.match(tool(local, 'relajo_status', { id: queued }), /status=queued .*reason=".*claude.*"/);
  assert.ok(tool(local, 'relajo_status', {}).includes(running));
  assert.ok(tool(local, 'relajo_sessions', {}).includes(orchestrator));
  assert.ok(ok(local, ['sessions', 'list']).includes(orchestrator));
  assert.match(tool(local, 'relajo_message', { session: orchestrator, message: 'status?' }), /^msg-/);
  ok(local, ['message', 'send', orchestrator, 'still there?']);
  assert.match(tool(local, 'relajo_stop', { id: queued }), /status=failed/);
  assert.match(ok(local, ['job', 'stop', running]), /status=failed/);
  assert.ok(ok(local, ['job', 'wait', running, queued, '--timeout', '20s']).includes(running));
  fs.writeFileSync(path.join(world.root, 'release'), '');
  const spawned = tool(local, 'relajo_spawn', { task: 'one more', tier: 'cheap' }).split('\n')[0];
  assert.ok(ok(local, ['job', 'wait', spawned, '--timeout', '30s']).includes('claude answer'));
});
