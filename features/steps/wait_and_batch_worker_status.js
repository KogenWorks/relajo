const { Given, When, Then, After, BeforeAll, AfterAll } = require('@cucumber/cucumber');
const assert = require('assert');
const fs = require('fs');
const os = require('os');
const path = require('path');
const { spawn, spawnSync } = require('child_process');

let buildDir;
let relBinary;

BeforeAll({ timeout: 600000 }, function () {
  buildDir = fs.mkdtempSync(path.join(os.tmpdir(), 'rel-wait-bin-'));
  relBinary = path.join(buildDir, 'rel');
  const built = spawnSync('go', ['build', '-o', relBinary, './cmd/rel'], { encoding: 'utf8' });
  assert.strictEqual(built.status, 0, built.stderr);
});

AfterAll(function () {
  fs.rmSync(buildDir, { recursive: true, force: true });
});

After(async function () {
  const world = this.waiting;
  if (!world) return;
  for (const id of world.held) spawnSync(relBinary, ['job', 'stop', id], { cwd: world.work, env: world.env });
  fs.rmSync(world.root, { recursive: true, force: true, maxRetries: 10, retryDelay: 200 });
});

const longAnswer = `first line of the answer\n${'x'.repeat(9000)}\nlast line of the answer`;

function script(world, name, body) {
  fs.writeFileSync(path.join(world.bin, name), `#!/bin/sh\n${body}\n`, { mode: 0o755 });
}

function writeConfig(world, extra = '') {
  const directory = path.join(world.home, '.config', 'relajo');
  fs.mkdirSync(directory, { recursive: true });
  fs.writeFileSync(path.join(directory, 'config.toml'),
    `db = "${world.db}"\n[tiers.cheap]\nharness = "claude"\nmodel = "stub-model"\n[tiers.review]\nharness = "codex"\nmodel = "stub-codex"\n${extra}`);
}

function rel(args, world, env = world.env) {
  const result = spawnSync(relBinary, args, { cwd: world.work, env, encoding: 'utf8', input: '', timeout: 90000 });
  assert.strictEqual(result.status, 0, `${result.stdout}${result.stderr}`);
  return result.stdout;
}

function rpc(world, method, params) {
  const input = `${JSON.stringify({ jsonrpc: '2.0', id: 1, method, params })}\n`;
  const result = spawnSync(relBinary, ['mcp'], { cwd: world.work, env: world.env, encoding: 'utf8', input, timeout: 60000 });
  assert.strictEqual(result.status, 0, result.stderr);
  return JSON.parse(result.stdout.trim()).result;
}

function tool(world, name, args) {
  const reply = rpc(world, 'tools/call', { name, arguments: args });
  assert.ok(!reply.isError, reply.content[0].text);
  return reply.content[0].text;
}

function spawnWorker(world, task, tier = 'cheap') {
  return tool(world, 'relajo_spawn', { task, tier }).split('\n')[0];
}

function held(world, name) {
  const id = spawnWorker(world, `hold ${name}`);
  world.held.push(id);
  return id;
}

function release(world, name) {
  fs.writeFileSync(path.join(world.root, `gate-${name}`), '');
}

function waitInBackground(world, args, env = world.env) {
  const child = spawn(relBinary, ['job', 'wait', ...args], { cwd: world.work, env, stdio: ['ignore', 'pipe', 'pipe'] });
  let output = '';
  child.stdout.on('data', (data) => { output += data; });
  child.stderr.on('data', (data) => { output += data; });
  return new Promise((resolve) => child.on('close', (status) => resolve({ status, output })));
}

function entry(text, id) {
  const start = text.indexOf(`job=${id} `);
  assert.ok(start >= 0, `no entry for ${id} in:\n${text}`);
  const next = text.indexOf('\njob=', start);
  return text.slice(start, next < 0 ? undefined : next);
}

function sleep(milliseconds) {
  return new Promise((resolve) => setTimeout(resolve, milliseconds));
}

function assertClean(text) {
  assert.ok(!text.includes('"type"'), `raw event envelope in:\n${text}`);
}

Given('a waiting machine with stub workers', function () {
  const world = { held: [] };
  this.waiting = world;
  world.root = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), 'rel-wait-')));
  for (const name of ['home', 'work', 'bin']) {
    world[name] = path.join(world.root, name);
    fs.mkdirSync(world[name]);
  }
  world.db = path.join(world.root, 'relajo.db');
  const longFile = path.join(world.root, 'long.jsonl');
  fs.writeFileSync(longFile, `${JSON.stringify({ type: 'result', subtype: 'success', result: longAnswer })}\n`);
  script(world, 'claude', `
previous=
for argument; do
  if [ "$previous" = --session-id ]; then printf '%s' "$argument" > "${world.root}/session-id"; fi
  previous=$argument
  task=$argument
done
echo '{"type":"system","subtype":"init"}'
case "$task" in
  "hold "*)
    name=\${task#hold }
    while [ ! -f "${world.root}/gate-$name" ] && [ -d "${world.root}" ]; do sleep 0.1; done
    printf '{"type":"result","result":"answer-%s"}\\n' "$name" ;;
  long) cat "${longFile}" ;;
  plain) printf 'plain worker notes\\n' ;;
  *) echo '{"type":"result","result":"quick-answer"}' ;;
esac`);
  script(world, 'codex', `
echo '{"type":"thread.started","thread_id":"stub-thread"}'
echo '{"type":"item.completed","item":{"type":"agent_message","text":"codex draft"}}'
echo '{"type":"item.completed","item":{"type":"agent_message","text":"codex final answer"}}'
echo '{"type":"turn.completed","usage":{"input_tokens":1,"output_tokens":1}}'`);
  world.env = { HOME: world.home, PATH: `${world.bin}:/usr/bin:/bin` };
  writeConfig(world);
});

Given('the caller has a two minute provider cache window', function () {
  const world = this.waiting;
  writeConfig(world, '[cache_ttls.claude]\nexplicit_minutes = 2\n');
  rel(['sessions', 'start', 'claude', '--tier', 'cheap', '--', 'register the caller'], world);
  world.caller = fs.readFileSync(path.join(world.root, 'session-id'), 'utf8');
});

When('the coordinator spawns a finishing worker and a held worker', { timeout: 60000 }, function () {
  const world = this.waiting;
  world.quick = spawnWorker(world, 'quick');
  world.slow = held(world, 'slow');
  rel(['job', 'wait', world.quick, '--timeout', '30s'], world);
});

Then('a status call with both ids reports each status and the finished answer', function () {
  const world = this.waiting;
  const text = tool(world, 'relajo_status', { ids: [world.quick, world.slow] });
  assert.ok(entry(text, world.quick).includes('status=finished') && entry(text, world.quick).includes('quick-answer'), text);
  assert.ok(/status=(queued|running)/.test(entry(text, world.slow)), text);
  assertClean(text);
});

Then('a status call without an id lists the active and the recent job', function () {
  const world = this.waiting;
  const text = tool(world, 'relajo_status', {});
  assert.ok(entry(text, world.quick).includes('status=finished') && text.includes('quick-answer'), text);
  assert.ok(/status=(queued|running)/.test(entry(text, world.slow)), text);
});

When('the coordinator spawns two held workers', function () {
  const world = this.waiting;
  world.one = held(world, 'one');
  world.two = held(world, 'two');
});

Then('waiting with an explicit timeout returns a partial progress summary', { timeout: 30000 }, function () {
  const world = this.waiting;
  const text = rel(['job', 'wait', world.one, world.two, '--timeout', '1s'], world);
  assert.ok(text.includes('timed out after 1s: 0 of 2 jobs ended'), text);
  for (const id of [world.one, world.two]) assert.ok(/status=(queued|running)/.test(entry(text, id)), text);
  assertClean(text);
});

Then('waiting for any returns once the first worker is released', { timeout: 30000 }, async function () {
  const world = this.waiting;
  const waiting = waitInBackground(world, [world.one, world.two, '--any', '--timeout', '20s']);
  await sleep(500);
  release(world, 'one');
  const { status, output } = await waiting;
  assert.strictEqual(status, 0, output);
  assert.ok(!output.includes('timed out'), output);
  assert.ok(entry(output, world.one).includes('status=finished') && entry(output, world.one).includes('answer-one'), output);
  assert.ok(/status=(queued|running)/.test(entry(output, world.two)), output);
});

Then('waiting for all returns once the second worker is released', { timeout: 30000 }, async function () {
  const world = this.waiting;
  let returned = false;
  const waiting = waitInBackground(world, [world.one, world.two, '--timeout', '20s']).then((result) => {
    returned = true;
    return result;
  });
  await sleep(1000);
  assert.ok(!returned, 'wait for all returned while a job was still pending');
  release(world, 'two');
  const { status, output } = await waiting;
  assert.strictEqual(status, 0, output);
  assert.ok(!output.includes('timed out'), output);
  for (const [id, answer] of [[world.one, 'answer-one'], [world.two, 'answer-two']]) {
    assert.ok(entry(output, id).includes('status=finished') && entry(output, id).includes(answer), output);
  }
  assertClean(output);
});

Then('waiting without a timeout gives up after one minute with partial progress', { timeout: 120000 }, async function () {
  const world = this.waiting;
  release(world, 'one');
  const started = Date.now();
  const { status, output } = await waitInBackground(world, [world.one, world.two], { ...world.env, RELAJO_SESSION: world.caller });
  assert.strictEqual(status, 0, output);
  assert.ok(Date.now() - started >= 55000, `returned too early:\n${output}`);
  assert.ok(output.includes('timed out after 1m0s: 1 of 2 jobs ended'), output);
  assert.ok(entry(output, world.one).includes('answer-one'), output);
  assert.ok(/status=running/.test(entry(output, world.two)), output);
});

function finishedResult(world, id) {
  rel(['job', 'wait', id, '--timeout', '30s'], world);
  const text = tool(world, 'relajo_status', { ids: [id] });
  assert.ok(text.includes('status=finished'), text);
  return text.slice(text.indexOf('\nresult:\n') + '\nresult:\n'.length);
}

Then('a claude worker answer longer than 4 KB is stored whole without event envelopes', { timeout: 60000 }, function () {
  const world = this.waiting;
  assert.strictEqual(finishedResult(world, spawnWorker(world, 'long')), longAnswer);
});

Then('a codex worker stores only its last message', { timeout: 60000 }, function () {
  const world = this.waiting;
  assert.strictEqual(finishedResult(world, spawnWorker(world, 'check', 'review')), 'codex final answer');
});

Then('a worker without structured output keeps its plain output', { timeout: 60000 }, function () {
  const world = this.waiting;
  assert.strictEqual(finishedResult(world, spawnWorker(world, 'plain')), 'plain worker notes');
});

Then('the initialization instructions and the spawn tool recommend background waiting and batch status', function () {
  const world = this.waiting;
  const { instructions } = rpc(world, 'initialize', {});
  const spawnTool = rpc(world, 'tools/list', {}).tools.find((candidate) => candidate.name === 'relajo_spawn');
  for (const text of [instructions, spawnTool.description]) {
    assert.ok(/rel job wait/.test(text) && /background/i.test(text), text);
    assert.ok(/not poll on a timer/i.test(text) && /one relajo_status call/i.test(text), text);
  }
  assert.ok(/delegate/i.test(instructions), instructions);
});
