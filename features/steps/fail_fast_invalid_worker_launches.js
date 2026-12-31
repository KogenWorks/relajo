const { Given, When, Then, After, BeforeAll, AfterAll } = require('@cucumber/cucumber');
const assert = require('assert');
const fs = require('fs');
const os = require('os');
const path = require('path');
const { spawn, spawnSync } = require('child_process');

let buildDir;
let relBinary;

BeforeAll({ timeout: 600000 }, function () {
  buildDir = fs.mkdtempSync(path.join(os.tmpdir(), 'rel-failfast-bin-'));
  relBinary = path.join(buildDir, 'rel');
  const built = spawnSync('go', ['build', '-o', relBinary, './cmd/rel'], { encoding: 'utf8' });
  assert.strictEqual(built.status, 0, built.stderr);
});

AfterAll(function () {
  fs.rmSync(buildDir, { recursive: true, force: true });
});

After(async function () {
  const world = this.failFast;
  if (!world) return;
  fs.writeFileSync(path.join(world.root, 'release'), '');
  for (const id of world.jobs) rel(world, ['job', 'stop', id]);
  if (world.service) {
    const closed = new Promise((resolve) => world.service.on('close', resolve));
    world.service.kill('SIGTERM');
    if (world.service.exitCode === null) await closed;
  }
  fs.rmSync(world.root, { recursive: true, force: true, maxRetries: 10, retryDelay: 200 });
});

function rel(world, args) {
  return spawnSync(relBinary, args, { cwd: world.work, env: world.env, encoding: 'utf8', input: '', timeout: 30000 });
}

function ok(world, args) {
  const result = rel(world, args);
  assert.strictEqual(result.status, 0, `${result.stdout}${result.stderr}`);
  return result.stdout.trim();
}

function tool(world, name, args) {
  const input = `${JSON.stringify({ jsonrpc: '2.0', id: 1, method: 'tools/call', params: { name, arguments: args } })}\n`;
  const result = spawnSync(relBinary, ['mcp'], { cwd: world.work, env: world.env, encoding: 'utf8', input, timeout: 30000 });
  assert.strictEqual(result.status, 0, result.stderr);
  const reply = JSON.parse(result.stdout.trim());
  assert.ok(reply.result, JSON.stringify(reply.error));
  return { failed: Boolean(reply.result.isError), text: reply.result.content[0].text };
}

function spawnWorker(world, task, tier) {
  const reply = tool(world, 'relajo_spawn', { task, tier });
  assert.ok(!reply.failed, reply.text);
  const id = reply.text.split('\n')[0];
  world.jobs.push(id);
  return id;
}

function jobLine(world, id) {
  const line = ok(world, ['job', 'list']).split('\n').find((candidate) => candidate.startsWith(`${id}:`));
  assert.ok(line, `no job ${id}`);
  return line;
}

async function until(what, check) {
  const deadline = Date.now() + 20000;
  while (!check()) {
    assert.ok(Date.now() < deadline, `timed out waiting for ${what()}`);
    await new Promise((resolve) => setTimeout(resolve, 100));
  }
}

async function ended(world, id) {
  await until(() => jobLine(world, id), () => /status=(finished|failed)/.test(jobLine(world, id)));
  return jobLine(world, id);
}

function alive(pid) {
  try {
    process.kill(pid, 0);
    return true;
  } catch {
    return false;
  }
}

function startService(world) {
  world.serviceOutput = '';
  world.service = spawn(relBinary, ['serve'], { cwd: world.work, env: world.env, stdio: ['ignore', 'pipe', 'pipe'] });
  world.service.stdout.on('data', (data) => { world.serviceOutput += data; });
  world.service.stderr.on('data', (data) => { world.serviceOutput += data; });
}

function queue(world, capability, script) {
  const id = ok(world, ['job', 'add', '--capability', capability, '--', 'sh', '-c', script]);
  world.jobs.push(id);
  return id;
}

const holdUntilReleased = (world) => `while [ ! -f "${world.root}/release" ] && [ -d "${world.root}" ]; do sleep 0.1; done`;

const suffixedTiers = ['low', 'medium', 'high', 'xhigh'];

Given('a fail-fast machine with stub harnesses', function () {
  const world = { jobs: [] };
  this.failFast = world;
  world.root = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), 'rel-failfast-')));
  for (const name of ['home', 'work', 'bin']) {
    world[name] = path.join(world.root, name);
    fs.mkdirSync(world[name]);
  }
  const stub = (name, body) => fs.writeFileSync(path.join(world.bin, name), `#!/bin/sh\n${body}\n`, { mode: 0o755 });
  stub('claude', `
for argument; do task=$argument; done
printf '%s\\n' "$@" > "${world.root}/argv-$task"
case "$task" in
  hang*) echo $$ > "${world.root}/pid-$task"; exec sleep 60 ;;
esac
echo '{"type":"result","result":"claude answer"}'`);
  stub('agy', `
printf '%s\\n' "$@" > "${world.root}/argv-$2"
case "$2" in
  plain) echo 'agy answer' ;;
  *) echo '{"type":"result","result":"agy answer"}' ;;
esac`);
  const directory = path.join(world.home, '.config', 'relajo');
  fs.mkdirSync(directory, { recursive: true });
  const tier = (name, harness, model) => `[tiers.${name}]\nharness = "${harness}"\nmodel = "${model}"\neffort = "medium"\n`;
  fs.writeFileSync(path.join(directory, 'config.toml'), [
    `db = "${path.join(world.root, 'relajo.db')}"\n`,
    tier('cheap', 'claude', 'stub-model'),
    tier('other', 'agy', 'stub-model'),
    ...suffixedTiers.map((suffix) => tier(`claude-${suffix}`, 'claude', `stub-model-${suffix}`)),
    ...suffixedTiers.map((suffix) => tier(`agy-${suffix}`, 'agy', `stub-model-${suffix}`)),
  ].join(''));
  world.env = { HOME: world.home, PATH: `${world.bin}:/usr/bin:/bin` };
});

Then('spawning and job add with an unknown capability fail naming the registered ones and queue nothing', function () {
  const world = this.failFast;
  ok(world, ['capability', 'add', 'registered-slot', '--max', '1']);
  const added = rel(world, ['job', 'add', '--capability', 'missing-slot', '--', 'true']);
  assert.notStrictEqual(added.status, 0, added.stdout);
  const spawned = tool(world, 'relajo_spawn', { task: 'nothing', capability: 'missing-slot' });
  assert.ok(spawned.failed, spawned.text);
  for (const text of [added.stdout + added.stderr, spawned.text]) {
    assert.ok(text.includes('missing-slot') && text.includes('registered-slot'), text);
  }
  assert.ok(!ok(world, ['job', 'list']).includes('status='), ok(world, ['job', 'list']));
});

When('two jobs are queued on a one slot capability registered without a host while the service runs', async function () {
  const world = this.failFast;
  ok(world, ['capability', 'add', 'single', '--max', '1']);
  startService(world);
  world.first = queue(world, 'single', holdUntilReleased(world));
  world.second = queue(world, 'single', 'true');
});

Then('the first runs locally and the second reports why it waits', { timeout: 30000 }, async function () {
  const world = this.failFast;
  await until(() => jobLine(world, world.first), () => jobLine(world, world.first).includes('status=running'));
  await until(() => jobLine(world, world.second), () => /status=queued .*reason="[^"]+"/.test(jobLine(world, world.second)));
  const status = tool(world, 'relajo_status', { id: world.second });
  assert.ok(/status=queued .*reason=".*single.*"/.test(status.text), status.text);
});

async function launchedArguments(world, tier) {
  const id = spawnWorker(world, `argv-of-${tier}`, tier);
  const line = await ended(world, id);
  assert.ok(line.includes('status=finished'), line);
  return fs.readFileSync(path.join(world.root, `argv-argv-of-${tier}`), 'utf8').split('\n');
}

Then('workers on suffixed models are launched without --effort', { timeout: 60000 }, async function () {
  const world = this.failFast;
  for (const harness of ['claude', 'agy']) {
    for (const suffix of suffixedTiers) {
      const args = await launchedArguments(world, `${harness}-${suffix}`);
      assert.ok(args.includes(`stub-model-${suffix}`), args.join(' '));
      assert.ok(!args.includes('--effort'), args.join(' '));
    }
  }
});

Then('workers on other models are launched with --effort', { timeout: 60000 }, async function () {
  for (const tier of ['cheap', 'other']) {
    const args = await launchedArguments(this.failFast, tier);
    assert.strictEqual(args[args.indexOf('--effort') + 1], 'medium', args.join(' '));
  }
});

Then('a finished agy worker result is exactly its answer', { timeout: 30000 }, async function () {
  const world = this.failFast;
  const line = await ended(world, spawnWorker(world, 'plain', 'other'));
  assert.ok(line.includes('status=finished') && line.includes('result="agy answer"'), line);
});

When('the service handles a dispatched, a waiting and a failing job', { timeout: 30000 }, async function () {
  const world = this.failFast;
  ok(world, ['capability', 'add', 'single', '--max', '1']);
  startService(world);
  world.first = queue(world, 'single', holdUntilReleased(world));
  world.second = queue(world, 'single', 'exit 3');
  await until(() => jobLine(world, world.first), () => jobLine(world, world.first).includes('status=running'));
  await until(() => jobLine(world, world.second), () => /reason=/.test(jobLine(world, world.second)));
  fs.writeFileSync(path.join(world.root, 'release'), '');
  await ended(world, world.second);
});

Then('the service output has a line for each of those events', async function () {
  const world = this.failFast;
  const expected = [/started/, new RegExp(`${world.first} dispatched`), new RegExp(`${world.second} waiting: .*single`), new RegExp(`${world.second} failed`)];
  await until(() => `log lines in:\n${world.serviceOutput}`, () => expected.every((pattern) => pattern.test(world.serviceOutput)));
});

When('one worker is running and another is queued behind it', { timeout: 30000 }, async function () {
  const world = this.failFast;
  ok(world, ['capability', 'add', 'claude', '--max', '1']);
  world.running = spawnWorker(world, 'hang-first', 'cheap');
  const pidFile = path.join(world.root, 'pid-hang-first');
  await until(() => jobLine(world, world.running), () => fs.existsSync(pidFile) && fs.readFileSync(pidFile, 'utf8').trim() !== '');
  world.harnessPid = Number(fs.readFileSync(pidFile, 'utf8'));
  world.queued = spawnWorker(world, 'hang-second', 'cheap');
  assert.ok(jobLine(world, world.queued).includes('status=queued'), jobLine(world, world.queued));
});

Then('relajo_stop ends the queued worker and the running worker with its harness process', { timeout: 30000 }, async function () {
  const world = this.failFast;
  for (const id of [world.queued, world.running]) {
    const reply = tool(world, 'relajo_stop', { id });
    assert.ok(!reply.failed && reply.text.includes('status=failed'), reply.text);
    assert.ok(jobLine(world, id).includes('status=failed'), jobLine(world, id));
  }
  await until(() => `harness ${world.harnessPid} to exit`, () => !alive(world.harnessPid));
  assert.ok(!fs.existsSync(path.join(world.root, 'pid-hang-second')), 'the stopped queued worker was launched');
});
