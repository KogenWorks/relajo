const { Given, When, Then, After } = require('@cucumber/cucumber');
const assert = require('assert');
const crypto = require('crypto');
const fs = require('fs');
const os = require('os');
const path = require('path');
const { spawnSync } = require('child_process');
const { setTimeout: sleep } = require('timers/promises');

const prefix = 'auto-close-handoff-and-notify-on-reply: ';

After({ tags: '@auto-close-handoff-and-notify-on-reply' }, function () {
  if (this.autoClose) fs.rmSync(this.autoClose.root, { recursive: true, force: true, maxRetries: 10, retryDelay: 200 });
});

function rel(world, args, { input = '', env = {} } = {}) {
  const result = spawnSync(world.rel, args, {
    cwd: world.root,
    env: { ...world.env, ...env },
    input,
    encoding: 'utf8',
    timeout: 60000,
  });
  assert.strictEqual(result.status, 0, `got exit ${result.status} from rel ${args.join(' ')}: ${result.stdout}${result.stderr}, want 0`);
  return result;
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
  rel(world, ['sessions', 'add', transcript, '--harness', 'claude', '--id', id]);
  return id;
}

function relajoMessage(world, caller, args, flags = []) {
  const request = { jsonrpc: '2.0', id: 1, method: 'tools/call', params: { name: 'relajo_message', arguments: args } };
  const out = rel(world, ['mcp', ...flags], { input: `${JSON.stringify(request)}\n`, env: { RELAJO_SESSION: caller } }).stdout;
  const reply = JSON.parse(out.trim());
  assert.ok(reply.result, `got ${out}, want a result`);
  return { isError: reply.result.isError, text: reply.result.content[0].text };
}

function log(file) {
  return fs.existsSync(file) ? fs.readFileSync(file, 'utf8') : '';
}

function resumes(world) {
  return log(world.launchLog).split('--resume ').length - 1;
}

function handoffLine(world, status, id) {
  return rel(world, ['message', 'handoff', 'list', '--status', status]).stdout.split('\n').find((line) => line.includes(id));
}

async function until(done) {
  const deadline = Date.now() + 30000;
  while (!done() && Date.now() < deadline) await sleep(200);
}

Given(`${prefix}a requester and an idle receiver session with a claude harness whose turn takes {int} seconds`, { timeout: 110000 }, function (seconds) {
  const root = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), 'rel-reply-')));
  const home = path.join(root, 'home');
  const bin = path.join(root, 'bin');
  const world = {
    root,
    rel: path.join(bin, 'rel'),
    launchLog: path.join(root, 'launched'),
    finishedLog: path.join(root, 'finished'),
    env: { HOME: home, PATH: `${bin}:/usr/bin:/bin` },
    handoffs: [],
  };
  this.autoClose = world;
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
  world.requester = addSession(world);
  world.receiver = addSession(world);
});

Given(`${prefix}a third session and a bystander session`, function () {
  const world = this.autoClose;
  world.third = addSession(world);
  world.bystander = addSession(world);
});

Given(`${prefix}the requester asked the receiver to {string} and to {string}, each with notify-me`, { timeout: 90000 }, function (first, second) {
  const world = this.autoClose;
  for (const message of [first, second]) {
    const sent = relajoMessage(world, world.requester, { session: world.receiver, message, 'notify-me': true });
    const handoff = /^handoff=(\S+)$/m.exec(sent.text);
    assert.ok(handoff, `got ${sent.text}, want a handoff= line`);
    world.handoffs.push(handoff[1]);
  }
});

Given(`${prefix}the requester asked the receiver to {string} with the third session to notify`, function (text) {
  const world = this.autoClose;
  const sent = rel(world, ['message', 'send', '--from', world.requester, '--then-notify', world.third, world.receiver, text]);
  const handoff = /^handoff=(\S+)$/m.exec(sent.stderr);
  assert.ok(handoff, `got ${sent.stderr}, want a handoff= line`);
  world.handoffs.push(handoff[1]);
});

When(`${prefix}the receiver replies {string} through relajo_message without wake, with a tool timeout of {int} second`, { timeout: 90000 }, function (text, seconds) {
  const world = this.autoClose;
  world.reply = relajoMessage(world, world.receiver, { session: world.requester, message: text }, ['--tool-timeout', `${seconds}s`]);
});

Then(`${prefix}the requester is resumed once, with {string}, and that turn finishes`, { timeout: 60000 }, async function (text) {
  const world = this.autoClose;
  assert.ok(!world.reply.isError, `got error ${world.reply.text}, want success`);
  const want = `--resume ${world.requester} ${text}`;
  await until(() => log(world.finishedLog).includes(want));
  assert.ok(log(world.finishedLog).includes(want), `got finished turns ${JSON.stringify(log(world.finishedLog))}, want ${want}`);
  assert.strictEqual(resumes(world), 1, `got launches ${JSON.stringify(log(world.launchLog))}, want one resume`);
});

Then(`${prefix}both handoffs are done with that reply as their result message`, function () {
  const world = this.autoClose;
  const message = world.reply.text.split('\n')[0];
  for (const id of world.handoffs) {
    const line = handoffLine(world, 'done', id);
    assert.ok(line && line.includes(`result_message=${message}`), `got ${line}, want ${id} done with result_message=${message}`);
  }
});

When(`${prefix}the bystander writes to the requester, the receiver writes to the bystander and the receiver asks the requester for owner approval`, function () {
  const world = this.autoClose;
  rel(world, ['message', 'send', '--from', world.bystander, world.requester, 'unrelated note']);
  rel(world, ['message', 'send', '--from', world.receiver, world.bystander, 'side question']);
  rel(world, ['message', 'send', '--from', world.receiver, '--needs-owner', world.requester, 'may I deploy']);
});

Then(`${prefix}the handoff is still open and no harness was launched`, function () {
  const world = this.autoClose;
  const id = world.handoffs[0];
  assert.ok(handoffLine(world, 'open', id), `got no open ${id}, want it open`);
  assert.strictEqual(log(world.launchLog), '');
});

When(`${prefix}the receiver replies {string} with rel message send`, { timeout: 90000 }, function (text) {
  const world = this.autoClose;
  rel(world, ['message', 'send', '--from', world.receiver, world.requester, text]);
});

Then(`${prefix}the requester is resumed with {string} and the third session with the completion of the handoff`, { timeout: 60000 }, async function (text) {
  const world = this.autoClose;
  const wants = [`--resume ${world.requester} ${text}`, `--resume ${world.third} Handoff ${world.handoffs[0]} `];
  await until(() => wants.every((want) => log(world.finishedLog).includes(want)));
  for (const want of wants) {
    assert.ok(log(world.finishedLog).includes(want), `got finished turns ${JSON.stringify(log(world.finishedLog))}, want ${want}`);
  }
  assert.strictEqual(resumes(world), 2, `got launches ${JSON.stringify(log(world.launchLog))}, want two resumes`);
});

Then(`${prefix}that handoff is done`, function () {
  const world = this.autoClose;
  assert.ok(handoffLine(world, 'done', world.handoffs[0]), `got no done ${world.handoffs[0]}, want it done`);
});
