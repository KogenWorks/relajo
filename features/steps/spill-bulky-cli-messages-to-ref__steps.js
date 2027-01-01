const assert = require('node:assert/strict');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const { spawnSync } = require('node:child_process');
const { Given, When, Then, After } = require('@cucumber/cucumber');

const prefix = 'spill-bulky-cli-messages-to-ref: ';
let builtRel;

function buildRel() {
  if (!builtRel) {
    const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'rel-spill-bin-'));
    const binary = path.join(dir, 'rel');
    process.on('exit', () => fs.rmSync(dir, { recursive: true, force: true }));
    const result = spawnSync('go', ['build', '-o', binary, './cmd/rel'], { encoding: 'utf8' });
    assert.equal(result.status, 0, `go build ./cmd/rel: ${result.stdout}${result.stderr}`);
    builtRel = binary;
  }
  return builtRel;
}

function rel(world, args) {
  return spawnSync(world.binary, ['--db', path.join(world.root, 'rel.db'), ...args], {
    cwd: world.root, env: world.env, encoding: 'utf8', timeout: 60000,
  });
}

function ok(world, args) {
  const result = rel(world, args);
  assert.equal(result.status, 0, `rel ${args.slice(0, 3).join(' ')} exited ${result.status}: ${result.stdout}${result.stderr}`);
  return result.stdout;
}

const words = (text) => text.split(' ').filter(Boolean);

function message(size) {
  const head = `note-${size} `;
  const end = ` end-of-${size}`;
  return head + 'x'.repeat(size - head.length - end.length) + end;
}

function send(world, size, flags) {
  const id = ok(world, ['message', 'send', 'receiver', ...words(flags), message(size)]).trim().split('\n')[0];
  world.sent.set(size, id);
}

function holds(file, body) {
  return fs.existsSync(file) && fs.statSync(file).isFile() && fs.readFileSync(file, 'utf8') === body;
}

After(function () {
  if (this.spillRef) fs.rmSync(this.spillRef.root, { recursive: true, force: true });
});

Given(prefix + 'a session that can receive messages', { timeout: 110000 }, function () {
  const binary = buildRel();
  const root = fs.mkdtempSync(path.join(os.tmpdir(), 'rel-spill-'));
  const config = path.join(root, 'config.toml');
  fs.writeFileSync(config, '');
  this.spillRef = { root, binary, sent: new Map(), env: { PATH: process.env.PATH, HOME: root, RELAJO_CONFIG: config } };
  const transcript = path.join(root, 'claude.jsonl');
  fs.writeFileSync(transcript, `${JSON.stringify({ type: 'user', timestamp: '2026-01-01T00:00:00Z', message: { content: 'hi' } })}\n`);
  ok(this.spillRef, ['sessions', 'add', transcript, '--harness', 'claude', '--id', 'receiver']);
});

Given(prefix + 'the spilled messages directory cannot be created', function () {
  fs.writeFileSync(path.join(this.spillRef.root, 'spilled-messages'), '');
});

When(prefix + 'I send a message of {int} bytes', function (size) {
  send(this.spillRef, size, '');
});

When(prefix + 'I send messages of {int} and {int} bytes with flags {string}', function (first, second, flags) {
  send(this.spillRef, first, flags);
  send(this.spillRef, second, flags);
});

When(prefix + 'I try to send a message of {int} bytes', function (size) {
  this.spillRef.attempt = rel(this.spillRef, ['message', 'send', 'receiver', message(size)]);
});

When(prefix + 'I run {string}', function (command) {
  this.spillRef.output = ok(this.spillRef, words(command));
});

Then(prefix + 'the spill file of the {int} byte message holds the whole message', function (size) {
  const { root, sent } = this.spillRef;
  const file = path.join(root, 'spilled-messages', `${sent.get(size)}.txt`);
  assert.ok(holds(file, message(size)), `${file} does not hold the ${size} byte message`);
});

Then(prefix + 'the output previews the {int} byte message without its end', function (size) {
  const { output } = this.spillRef;
  assert.ok(output.includes(`note-${size}`), `no preview of the ${size} byte message in ${output.slice(0, 600)}`);
  assert.ok(!output.includes(`end-of-${size}`), `the ${size} byte message is printed up to its end`);
});

Then(prefix + 'the output names a file holding the whole {int} byte message', function (size) {
  const { output } = this.spillRef;
  const named = output.match(/\/[^\s"]+/g) || [];
  assert.ok(named.some((file) => holds(file, message(size))), `no path in the output names a file holding the ${size} byte message: ${output.slice(0, 600)}`);
});

Then(prefix + 'the output holds the whole {int} byte message', function (size) {
  const { output } = this.spillRef;
  assert.ok(output.includes(message(size)), `the ${size} byte message is not printed whole: ${output.slice(0, 600)}`);
});

Then(prefix + 'the send fails', function () {
  const { status, stdout } = this.spillRef.attempt;
  assert.ok(Number.isInteger(status) && status !== 0, `rel message send exited ${status} with ${stdout}, want a failure`);
});

Then(prefix + 'listing all messages shows no {int} byte message', function (size) {
  const output = ok(this.spillRef, ['message', 'list', '--full']);
  assert.ok(!output.includes(`note-${size}`), `the ${size} byte message was stored: ${output.slice(0, 600)}`);
});
