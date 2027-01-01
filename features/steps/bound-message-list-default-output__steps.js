const { Given, When, Then, After } = require('@cucumber/cucumber');
const assert = require('assert');
const fs = require('fs');
const os = require('os');
const path = require('path');
const { spawnSync } = require('child_process');

const prefix = 'bounded message list:';

function run(world, command, args) {
  const result = spawnSync(command, args, { env: world.env, encoding: 'utf8', timeout: 500000 });
  assert.strictEqual(result.status, 0, `${result.stdout}${result.stderr}`);
  return result.stdout;
}

const rel = (world, args) => run(world, world.binary, ['--db', path.join(world.root, 'rel.db'), ...args]);
const label = (number) => `note-${String(number).padStart(2, '0')}`;
const body = (number) => `${label(number)} ${'x'.repeat(300)} end-of-${label(number)}`;

After(function () {
  if (this.boundMessageList) fs.rmSync(this.boundMessageList.root, { recursive: true, force: true });
});

Given(`${prefix} a session that received {int} long messages`, { timeout: 600000 }, function (count) {
  const root = fs.mkdtempSync(path.join(os.tmpdir(), 'rel-msglist-'));
  const world = { root, binary: path.join(root, 'rel') };
  this.boundMessageList = world;
  world.env = { ...process.env };
  run(world, 'go', ['build', '-o', world.binary, './cmd/rel']);
  world.env = { PATH: process.env.PATH, HOME: root, RELAJO_CONFIG: path.join(root, 'config.toml') };
  fs.writeFileSync(world.env.RELAJO_CONFIG, '');
  const transcript = path.join(root, 'claude.jsonl');
  fs.writeFileSync(transcript, `${JSON.stringify({ type: 'user', timestamp: '2026-01-01T00:00:00Z', message: { content: 'hi' } })}\n`);
  rel(world, ['sessions', 'add', transcript, '--harness', 'claude', '--id', 'receiver']);
  for (let number = 1; number <= count; number++) {
    rel(world, ['message', 'send', 'receiver', body(number)]);
  }
});

When(`${prefix} I list messages with no flags`, function () {
  this.boundMessageList.output = rel(this.boundMessageList, ['message', 'list']);
});

When(`${prefix} I list messages with {string}`, function (flags) {
  this.boundMessageList.output = rel(this.boundMessageList, ['message', 'list', ...flags.split(' ')]);
});

Then(`${prefix} the output is at most {int} bytes`, function (limit) {
  const size = Buffer.byteLength(this.boundMessageList.output);
  assert.ok(size <= limit, `got ${size} bytes, want at most ${limit}`);
});

Then(`${prefix} message {int} is previewed without its ending`, function (number) {
  const { output } = this.boundMessageList;
  assert.ok(output.includes(label(number)) && !output.includes(`end-of-${label(number)}`), `got ${output}, want a preview of ${label(number)}`);
});

Then(`${prefix} message {int} is not listed`, function (number) {
  const { output } = this.boundMessageList;
  assert.ok(!output.includes(label(number)), `got ${output}, want no ${label(number)}`);
});

Then(`${prefix} messages {int} to {int} have complete bodies`, function (first, last) {
  const { output } = this.boundMessageList;
  for (let number = first; number <= last; number++) {
    assert.ok(output.includes(body(number)), `got ${output}, want the complete body of ${label(number)}`);
  }
});
