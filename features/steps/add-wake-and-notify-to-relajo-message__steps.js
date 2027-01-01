const { Given, When, Then, After } = require('@cucumber/cucumber');
const assert = require('assert');
const crypto = require('crypto');
const fs = require('fs');
const os = require('os');
const path = require('path');
const { spawnSync } = require('child_process');
const { setTimeout: sleep } = require('timers/promises');

const prefix = 'add-wake-and-notify-to-relajo-message: ';
const tag = '@add-wake-and-notify-to-relajo-message';

After({ tags: tag }, function () {
  if (this.wakeNotify) fs.rmSync(this.wakeNotify.root, { recursive: true, force: true, maxRetries: 10, retryDelay: 200 });
});

function rel(world, args, extra = {}) {
  return spawnSync(world.rel, args, {
    cwd: world.root,
    env: { ...world.env, ...extra.env },
    input: extra.input || '',
    encoding: 'utf8',
    timeout: 60000,
  });
}

function ok(world, args, extra) {
  const result = rel(world, args, extra);
  assert.strictEqual(result.status, 0, `got exit ${result.status} from rel ${args.join(' ')}: ${result.stdout}${result.stderr}, want 0`);
  return result.stdout;
}

function addSession(world) {
  const id = crypto.randomUUID();
  const transcript = path.join(world.root, `${id}.jsonl`);
  const entry = {
    type: 'assistant',
    timestamp: new Date(Date.now() - 5 * 60 * 1000).toISOString(),
    message: { role: 'assistant', stop_reason: 'end_turn', content: [{ type: 'text', text: 'waiting' }] },
  };
  fs.writeFileSync(transcript, `${JSON.stringify(entry)}\n`);
  ok(world, ['sessions', 'add', transcript, '--harness', 'claude', '--id', id]);
  return id;
}

function mcp(world, method, params, { caller, flags = [] } = {}) {
  const input = `${JSON.stringify({ jsonrpc: '2.0', id: 1, method, params })}\n`;
  const env = caller ? { RELAJO_SESSION: caller } : {};
  const reply = JSON.parse(ok(world, ['mcp', ...flags], { input, env }).trim());
  assert.ok(reply.result, `got ${JSON.stringify(reply)}, want a result`);
  return reply.result;
}

function send(world, args, options) {
  const result = mcp(world, 'tools/call', { name: 'relajo_message', arguments: args }, options);
  return { isError: result.isError, text: result.content[0].text };
}

function launches(world) {
  return fs.existsSync(world.launchLog) ? fs.readFileSync(world.launchLog, 'utf8') : '';
}

function listed(world, text) {
  return ok(world, ['message', 'list']).split('\n').filter((line) => line.includes(text));
}

Given(`${prefix}a calling session and an idle target session with a claude harness whose turn takes {int} seconds`, { timeout: 110000 }, function (seconds) {
  const root = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), 'rel-mcp-wake-')));
  const home = path.join(root, 'home');
  const bin = path.join(root, 'bin');
  const world = {
    root,
    rel: path.join(bin, 'rel'),
    launchLog: path.join(root, 'launched'),
    finishedLog: path.join(root, 'finished'),
    env: { HOME: home, PATH: `${bin}:/usr/bin:/bin` },
  };
  this.wakeNotify = world;
  fs.mkdirSync(path.join(home, '.config', 'relajo'), { recursive: true });
  fs.mkdirSync(bin);
  fs.writeFileSync(path.join(home, '.config', 'relajo', 'config.toml'), `db = "${path.join(root, 'relajo.db')}"\n[tiers.cheap]\nharness = "claude"\nmodel = "stub-model"\n`);
  const built = spawnSync('go', ['build', '-o', world.rel, './cmd/rel'], { encoding: 'utf8' });
  assert.strictEqual(built.status, 0, built.stderr);
  fs.writeFileSync(path.join(bin, 'claude'), `#!/bin/sh
echo "$*" >> "${world.launchLog}"
sleep ${seconds}
echo "$*" >> "${world.finishedLog}"
`, { mode: 0o755 });
  world.caller = addSession(world);
  world.target = addSession(world);
});

When(`${prefix}the agent lists the MCP tools`, function () {
  this.wakeNotify.tools = mcp(this.wakeNotify, 'tools/list', {}).tools;
});

Then(`${prefix}relajo_message offers the optional booleans {string} and {string}`, function (first, second) {
  const schema = this.wakeNotify.tools.find((tool) => tool.name === 'relajo_message').inputSchema;
  for (const name of [first, second]) {
    assert.deepStrictEqual(schema.properties[name], { type: 'boolean' }, `${name}: got ${JSON.stringify(schema.properties)}, want a boolean`);
  }
  assert.deepStrictEqual(schema.required, ['session', 'message']);
});

When(`${prefix}the agent sends {string} to the target without wake`, { timeout: 90000 }, function (text) {
  const world = this.wakeNotify;
  world.quiet = send(world, { session: world.target, message: text }, { caller: world.caller });
});

Then(`${prefix}{string} is queued and no harness is launched`, function (text) {
  const world = this.wakeNotify;
  assert.ok(!world.quiet.isError, world.quiet.text);
  const lines = listed(world, text);
  assert.ok(lines.length === 1 && lines[0].includes('status=undelivered'), `got ${lines}, want one undelivered message`);
  assert.strictEqual(launches(world), '');
});

When(`${prefix}the agent sends {string} to the target with wake and a tool timeout of {int} second`, { timeout: 90000 }, function (text, seconds) {
  const world = this.wakeNotify;
  world.woken = send(world, { session: world.target, message: text, wake: true }, { caller: world.caller, flags: ['--tool-timeout', `${seconds}s`] });
});

Then(`${prefix}the target is resumed with {string}, its turn finishes and the call succeeds`, { timeout: 90000 }, async function (text) {
  const world = this.wakeNotify;
  assert.ok(!world.woken.isError, `got error ${world.woken.text}, want success`);
  const deadline = Date.now() + 30000;
  let finished = '';
  let lines = [];
  for (;;) {
    finished = fs.existsSync(world.finishedLog) ? fs.readFileSync(world.finishedLog, 'utf8') : '';
    lines = listed(world, text);
    const done = finished.includes(`--resume ${world.target} ${text}`) && lines.length === 1 && lines[0].includes('status=delivered');
    if (done || Date.now() > deadline) break;
    await sleep(200);
  }
  assert.ok(finished.includes(`--resume ${world.target} ${text}`), `got finished turns ${JSON.stringify(finished)}, want the target resumed with ${text}`);
  assert.ok(lines.length === 1 && lines[0].includes('status=delivered'), `got ${lines}, want one delivered message`);
});

When(`${prefix}the agent sends {string} to the target with notify-me`, { timeout: 90000 }, function (text) {
  const world = this.wakeNotify;
  world.asked = send(world, { session: world.target, message: text, 'notify-me': true }, { caller: world.caller });
});

Then(`${prefix}an open handoff from the target back to the calling session is recorded and named in the result`, function () {
  const world = this.wakeNotify;
  assert.ok(!world.asked.isError, `got error ${world.asked.text}, want success`);
  const message = world.asked.text.split('\n')[0];
  const handoff = /^handoff=(\S+)$/m.exec(world.asked.text);
  assert.ok(handoff, `got ${world.asked.text}, want a handoff= line`);
  world.handoff = handoff[1];
  const listing = ok(world, ['message', 'handoff', 'list', '--status', 'open']);
  for (const want of [world.handoff, `from=${world.caller}`, `to=${world.target}`, `notify=${world.caller}`, `message=${message}`]) {
    assert.ok(listing.includes(want), `got ${listing}, want ${want}`);
  }
  assert.strictEqual(launches(world), '');
});

When(`${prefix}the handoff is marked done with proof {string}`, { timeout: 90000 }, function (proof) {
  const world = this.wakeNotify;
  ok(world, ['message', 'handoff', 'done', world.handoff, '--proof', proof]);
});

Then(`${prefix}the calling session is resumed with a notification containing {string}`, function (proof) {
  const world = this.wakeNotify;
  const log = launches(world);
  assert.ok(log.includes(`--resume ${world.caller} `) && log.includes(proof), `got ${JSON.stringify(log)}, want the caller resumed with ${proof}`);
});

When(`${prefix}an agent with no session of its own sends {string} with notify-me and wake`, { timeout: 90000 }, function (text) {
  const world = this.wakeNotify;
  world.anonymous = send(world, { session: world.target, message: text, 'notify-me': true, wake: true });
});

Then(`${prefix}the call is refused naming {string} and {string} is not sent`, function (name, text) {
  const world = this.wakeNotify;
  assert.ok(world.anonymous.isError, `got success ${world.anonymous.text}, want a refusal`);
  assert.ok(world.anonymous.text.includes(name), `got ${world.anonymous.text}, want it to name ${name}`);
  assert.deepStrictEqual(listed(world, text), []);
  assert.strictEqual(launches(world), '');
});
