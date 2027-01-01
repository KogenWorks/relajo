const assert = require('node:assert/strict');
const crypto = require('node:crypto');
const fs = require('node:fs');
const http = require('node:http');
const net = require('node:net');
const os = require('node:os');
const path = require('node:path');
const { spawn, execFileSync } = require('node:child_process');
const { setTimeout: sleep } = require('node:timers/promises');
const { Given, When, Then, After } = require('@cucumber/cucumber');

const prefix = 'wake-idle-sessions-on-peer-message: ';
const tag = '@wake-idle-sessions-on-peer-message';
let builtRel;

function buildRel() {
  if (!builtRel) {
    const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'wk-bin-'));
    builtRel = path.join(dir, 'rel');
    execFileSync('go', ['build', '-o', builtRel, './cmd/rel'], { stdio: 'pipe' });
    process.on('exit', () => fs.rmSync(dir, { recursive: true, force: true }));
  }
  return builtRel;
}

function run(world, args, { input = '', env = {} } = {}) {
  return new Promise((resolve, reject) => {
    const child = spawn(world.rel, args, { cwd: world.root, env: { ...world.env, ...env }, timeout: 60000 });
    let stdout = '';
    let stderr = '';
    child.stdout.on('data', (d) => { stdout += d; });
    child.stderr.on('data', (d) => { stderr += d; });
    child.on('error', reject);
    child.on('close', (status) => {
      if (status !== 0) reject(new Error(`got exit ${status} from rel ${args.join(' ')}: ${stdout}${stderr}, want 0`));
      else resolve({ stdout, stderr });
    });
    child.stdin.end(input);
  });
}

async function waitFor(check, what) {
  const deadline = Date.now() + 20000;
  for (;;) {
    const value = await check();
    if (value) return;
    assert.ok(Date.now() < deadline, `timed out, want ${what()}`);
    await sleep(100);
  }
}

function calls(world, text) {
  if (!fs.existsSync(world.callLog)) return [];
  return fs.readFileSync(world.callLog, 'utf8').split('\n').filter(Boolean).map((line) => JSON.parse(line))
    .filter((argv) => argv.some((arg) => arg.includes(text)));
}

async function messageLine(world) {
  const { stdout } = await run(world, ['message', 'list']);
  return stdout.split('\n').find((line) => line.includes(world.text)) || '';
}

async function assertStatus(world, status) {
  let line = '';
  await waitFor(async () => {
    line = await messageLine(world);
    return line.includes(`status=${status}`);
  }, () => `status=${status}, got ${line}`);
}

function wakeLines(world, log) {
  const lines = log.split('\n').filter((line) => line.includes(world.messageId));
  return {
    attempts: lines.filter((line) => line.includes('wake attempt')),
    outcomes: lines.filter((line) => !line.includes('wake attempt')),
  };
}

function hasOutcome(world, log, result) {
  return wakeLines(world, log).outcomes.some((line) => new RegExp(`\\b${result}\\b`).test(line));
}

function assertWakeLog(world, log, result) {
  assert.ok(wakeLines(world, log).attempts.some((line) => line.includes(world.target)), `got log ${JSON.stringify(log)}, want a wake attempt line for ${world.messageId} and ${world.target}`);
  assert.ok(hasOutcome(world, log, result), `got log ${JSON.stringify(log)}, want an outcome line for ${world.messageId} saying ${result}`);
}

function writeTranscript(world, ageMinutes) {
  const entry = {
    type: 'assistant',
    timestamp: new Date(Date.now() - ageMinutes * 60 * 1000).toISOString(),
    message: { role: 'assistant', stop_reason: 'end_turn', content: [{ type: 'text', text: 'working' }] },
  };
  fs.writeFileSync(world.transcript, `${JSON.stringify(entry)}\n`);
}

async function claudeHooks(world, socket, permissionMode) {
  const env = { CLAUDE_CODE_MESSAGING_SOCKET: socket };
  for (const [event, name] of [['user-prompt-submit', 'UserPromptSubmit'], ['stop', 'Stop']]) {
    const payload = { session_id: world.target, hook_event_name: name, cwd: world.root, permission_mode: permissionMode };
    await run(world, ['hook', 'run', event], { input: JSON.stringify(payload), env });
  }
}

async function agyServer(world, runState) {
  world.runState = runState;
  world.agyServer = http.createServer((request, response) => {
    request.resume();
    request.on('end', () => {
      response.setHeader('content-type', 'application/json');
      response.end(JSON.stringify({ id: world.target, state: { runState: world.runState } }));
    });
  });
  await new Promise((resolve) => world.agyServer.listen(0, '127.0.0.1', resolve));
  const dir = path.join(world.env.HOME, '.gemini', 'antigravity-cli', 'daemon');
  fs.mkdirSync(dir, { recursive: true });
  const info = { pid: process.pid, port: world.agyServer.address().port, csrfToken: 'stub-token', startedAt: Math.floor(Date.now() / 1000) };
  fs.writeFileSync(path.join(dir, 'cli-server.json'), JSON.stringify(info), { mode: 0o600 });
}

async function agyHook(world, event, name) {
  const payload = { conversationId: world.target, rootConversationId: world.target, hookEventName: name, cwd: world.root };
  return run(world, ['hook', 'run', event], { input: JSON.stringify(payload) });
}

function listen(world) {
  world.socket = path.join(world.root, 's.sock');
  world.received = '';
  world.server = net.createServer((connection) => {
    connection.on('data', (d) => { world.received += d; });
    connection.on('error', () => {});
  });
  return new Promise((resolve, reject) => {
    world.server.once('error', reject);
    world.server.listen(world.socket, resolve);
  });
}

After({ tags: tag }, async function () {
  const world = this.peerWake;
  if (!world) return;
  if (world.serve && world.serve.exitCode === null) {
    const closed = new Promise((resolve) => world.serve.once('close', resolve));
    world.serve.kill('SIGTERM');
    const timer = setTimeout(() => world.serve.kill('SIGKILL'), 10000);
    await closed;
    clearTimeout(timer);
  }
  if (world.server) world.server.close();
  if (world.agyServer) {
    world.agyServer.closeAllConnections();
    world.agyServer.close();
  }
  fs.rmSync(world.root, { recursive: true, force: true, maxRetries: 10, retryDelay: 200 });
});

Given(`${prefix}an isolated machine with stub harnesses`, { timeout: 110000 }, function () {
  const root = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), 'wk-')));
  const home = path.join(root, 'home');
  const bin = path.join(root, 'bin');
  const world = {
    root,
    rel: buildRel(),
    callLog: path.join(root, 'calls'),
    failFlag: path.join(root, 'fail'),
    env: { HOME: home, PATH: `${bin}:/usr/bin:/bin` },
    target: crypto.randomUUID(),
    serveLog: '',
  };
  this.peerWake = world;
  fs.mkdirSync(path.join(home, '.config', 'relajo'), { recursive: true });
  fs.mkdirSync(bin);
  const candidates = ['claude', 'codex', 'agy']
    .map((harness) => `[[tiers.cheap.candidates]]\nharness = "${harness}"\nmodel = "stub-model"\n`).join('');
  fs.writeFileSync(path.join(home, '.config', 'relajo', 'config.toml'), `db = "${path.join(root, 'relajo.db')}"\n${candidates}`);
  for (const name of ['claude', 'codex', 'agy']) {
    fs.writeFileSync(path.join(bin, name), `#!${process.execPath}
const fs = require('node:fs');
const args = process.argv.slice(2);
fs.appendFileSync(${JSON.stringify(world.callLog)}, JSON.stringify(['${name}', ...args]) + '\\n');
if (fs.existsSync(${JSON.stringify(world.failFlag)}) && args.includes('--resume')) process.exit(1);
`, { mode: 0o755 });
  }
});

Given(`${prefix}an idle claude session whose hooks reported a listening messaging socket in {string} mode`, async function (mode) {
  const world = this.peerWake;
  await listen(world);
  await claudeHooks(world, world.socket, mode);
});

Given(`${prefix}an idle claude session whose hooks reported a messaging socket nothing listens on`, async function () {
  const world = this.peerWake;
  await claudeHooks(world, path.join(world.root, 'gone.sock'), 'default');
});

Given(`${prefix}an idle codex session`, async function () {
  const world = this.peerWake;
  await run(world, ['sessions', 'add', path.join(world.root, 'none.jsonl'), '--harness', 'codex', '--id', world.target, '--kind', 'interactive']);
});

Given(`${prefix}an idle agy session`, async function () {
  const world = this.peerWake;
  await agyHook(world, 'pre-invocation', 'PreInvocation');
  await agyHook(world, 'stop', 'Stop');
});

Given(`${prefix}the Antigravity shared server reports the conversation as {string}`, async function (runState) {
  await agyServer(this.peerWake, runState);
});

Given(`${prefix}an interactive claude session in the middle of a turn`, async function () {
  const world = this.peerWake;
  world.transcript = path.join(world.root, `${world.target}.jsonl`);
  writeTranscript(world, 0);
  await run(world, ['sessions', 'add', world.transcript, '--harness', 'claude', '--id', world.target, '--kind', 'interactive']);
});

When(`${prefix}a peer sends {string} to the session with wake`, { timeout: 90000 }, async function (text) {
  const world = this.peerWake;
  world.text = text;
  world.sent = await run(world, ['message', 'send', world.target, text, '--wake', '--from', 'peer-session']);
  world.messageId = world.sent.stdout.split('\n')[0].trim();
});

When(`${prefix}rel serve runs`, function () {
  const world = this.peerWake;
  world.serve = spawn(world.rel, ['serve'], { cwd: world.root, env: world.env, stdio: ['ignore', 'ignore', 'pipe'] });
  world.serve.stderr.on('data', (d) => { world.serveLog += d; });
});

When(`${prefix}the Antigravity run state becomes {string}`, function (runState) {
  this.peerWake.runState = runState;
});

When(`${prefix}the claude harness accepts resumes again`, function () {
  fs.rmSync(this.peerWake.failFlag);
});

When(`${prefix}the claude turn ends`, function () {
  writeTranscript(this.peerWake, 10);
});

When(`${prefix}the claude harness starts refusing to resume`, function () {
  fs.writeFileSync(this.peerWake.failFlag, '');
});

Then(`${prefix}the socket receives a user message carrying the text and message id`, async function () {
  const world = this.peerWake;
  const matches = () => world.received.split('\n').filter(Boolean).map((line) => JSON.parse(line)).filter((entry) =>
    entry.type === 'user' && entry.message.role === 'user' &&
    entry.message.content.includes(world.text) && entry.message.content.includes(world.messageId));
  await waitFor(() => world.received.endsWith('\n') && matches().length > 0, () => `a user line with ${world.text}, got ${JSON.stringify(world.received)}`);
  assert.equal(matches().length, 1, `got ${JSON.stringify(world.received)}, want one user line`);
  assert.deepEqual(calls(world, world.text), []);
});

Then(`${prefix}the socket receives nothing`, async function () {
  await sleep(500);
  assert.equal(this.peerWake.received, '');
});

Then(`${prefix}claude is resumed headlessly with the text`, function () {
  const world = this.peerWake;
  const got = calls(world, world.text);
  assert.equal(got.length, 1, `got calls ${JSON.stringify(got)}, want one claude resume`);
  assert.equal(got[0][0], 'claude');
  assert.ok(got[0].includes('--print') && got[0][got[0].indexOf('--resume') + 1] === world.target, `got ${JSON.stringify(got[0])}, want --print --resume ${world.target}`);
});

Then(`${prefix}the text is queued on the codex thread and the thread is resumed`, function () {
  const world = this.peerWake;
  const got = calls(world, world.text);
  assert.equal(got.length, 1, `got calls ${JSON.stringify(got)}, want one codex queue`);
  const argv = got[0];
  assert.deepEqual(argv.slice(0, 2), ['codex', 'queue']);
  assert.ok(argv.includes(world.target), `got ${JSON.stringify(argv)}, want thread ${world.target}`);
  assert.ok(argv.includes('--resume'), `got ${JSON.stringify(argv)}, want --resume`);
  assert.ok(!world.sent.stderr.includes('codex has no message delivery yet'), `got ${world.sent.stderr}, want no delivery warning`);
});

Then(`${prefix}agy resumes the conversation with the text`, function () {
  const world = this.peerWake;
  const got = calls(world, world.text);
  assert.equal(got.length, 1, `got calls ${JSON.stringify(got)}, want one agy resume`);
  assert.equal(got[0][0], 'agy');
  assert.equal(got[0][got[0].indexOf('--conversation') + 1], world.target);
});

Then(`${prefix}the message is marked delivered`, async function () {
  await assertStatus(this.peerWake, 'delivered');
});

Then(`${prefix}the sending command logs the wake attempt and a delivered outcome`, function () {
  assertWakeLog(this.peerWake, this.peerWake.sent.stderr, 'delivered');
});

Then(`${prefix}the sending command also logs the failed socket attempt`, function () {
  const world = this.peerWake;
  assertWakeLog(world, world.sent.stderr, 'failed');
});

Then(`${prefix}nothing is launched and the message is undelivered`, async function () {
  const world = this.peerWake;
  assert.deepEqual(calls(world, world.text), []);
  await assertStatus(world, 'undelivered');
});

Then(`${prefix}the sending command logs the wake attempt and an outcome short of delivery`, function () {
  const world = this.peerWake;
  const { attempts, outcomes } = wakeLines(world, world.sent.stderr);
  assert.ok(attempts.length > 0 && outcomes.length > 0, `got log ${JSON.stringify(world.sent.stderr)}, want an attempt and an outcome for ${world.messageId}`);
  assert.ok(!hasOutcome(world, world.sent.stderr, 'delivered'), `got log ${JSON.stringify(world.sent.stderr)}, want no delivered outcome`);
});

Then(`${prefix}rel serve launches nothing while the session is busy`, async function () {
  const world = this.peerWake;
  await sleep(2000);
  assert.equal(world.serve.exitCode, null, `rel serve exited: ${world.serveLog}`);
  assert.deepEqual(calls(world, world.text), []);
  await assertStatus(world, 'undelivered');
});

async function assertServeResumed(world, harness, flag) {
  await waitFor(() => hasOutcome(world, world.serveLog, 'delivered'), () => `a delivered outcome, got ${JSON.stringify(world.serveLog)}`);
  assertWakeLog(world, world.serveLog, 'delivered');
  await assertStatus(world, 'delivered');
  await sleep(1500);
  const got = calls(world, world.text);
  assert.equal(got.length, 1, `got calls ${JSON.stringify(got)}, want one ${harness} resume`);
  assert.equal(got[0][0], harness);
  assert.equal(got[0][got[0].indexOf(flag) + 1], world.target);
}

Then(`${prefix}rel serve resumes claude with the text and logs a delivered outcome`, { timeout: 60000 }, async function () {
  await assertServeResumed(this.peerWake, 'claude', '--resume');
});

Then(`${prefix}rel serve resumes agy with the text and logs a delivered outcome`, { timeout: 60000 }, async function () {
  await assertServeResumed(this.peerWake, 'agy', '--conversation');
});

Then(`${prefix}rel serve logs a failed outcome and keeps the message undelivered`, { timeout: 60000 }, async function () {
  const world = this.peerWake;
  await waitFor(() => hasOutcome(world, world.serveLog, 'failed'), () => `a failed outcome, got ${JSON.stringify(world.serveLog)}`);
  assertWakeLog(world, world.serveLog, 'failed');
  await assertStatus(world, 'undelivered');
});

Then(`${prefix}rel serve tries again and delivers the message`, { timeout: 60000 }, async function () {
  const world = this.peerWake;
  await waitFor(() => hasOutcome(world, world.serveLog, 'delivered'), () => `a delivered outcome, got ${JSON.stringify(world.serveLog)}`);
  await assertStatus(world, 'delivered');
  const got = calls(world, world.text);
  assert.ok(got.length >= 2, `got calls ${JSON.stringify(got)}, want the failed attempt and a later one`);
  assert.equal(wakeLines(world, world.serveLog).attempts.length, got.length, `got log ${JSON.stringify(world.serveLog)}, want one attempt line per launch`);
});
