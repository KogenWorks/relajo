const assert = require('node:assert/strict');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const { execFileSync, spawnSync } = require('node:child_process');
const { Given, When, Then, After } = require('@cucumber/cucumber');

const prefix = 'kv-ref-worker-and-peer-comms: ';
const session = '5b0f7a52-3c1e-4c55-9d0a-2f6e8c1b4a90';
let builtRel;

function buildRel() {
  if (!builtRel) {
    const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'rel-bin-'));
    builtRel = path.join(dir, 'rel');
    execFileSync('go', ['build', '-o', builtRel, './cmd/rel'], { stdio: 'pipe' });
    process.on('exit', () => fs.rmSync(dir, { recursive: true, force: true }));
  }
  return builtRel;
}

const fakeClaude = `#!${process.execPath}
require('node:fs').appendFileSync(process.env.FAKE_RECORD, JSON.stringify(process.argv.slice(2)) + '\\n');
`;

function run(world, args, input) {
  const result = spawnSync(world.rel, ['--db', world.db, ...args], {
    cwd: world.work, env: world.env, input, encoding: 'utf8', timeout: 60000,
  });
  assert.equal(result.status, 0, `rel ${args.join(' ')} exited ${result.status}: ${result.stdout}${result.stderr}`);
  return result.stdout;
}

function mcp(world, method, params) {
  const request = JSON.stringify({ jsonrpc: '2.0', id: 1, method, params });
  return JSON.parse(run(world, ['mcp'], `${request}\n`).trim().split('\n')[0]).result;
}

function hook(world, event, input) {
  return run(world, ['hook', 'run', event], JSON.stringify({ session_id: session, cwd: world.work, ...input }));
}

function message(size) {
  const end = `end-of-${size}`;
  let body = 'status: done\nsummary: ledger totals checked\n';
  for (let line = 0; body.length < size; line++) body += `row ${line}: total matches\n`;
  return body.slice(0, size - end.length - 1) + '\n' + end;
}

function send(world, size, extra) {
  const result = mcp(world, 'tools/call', {
    name: 'relajo_message',
    arguments: { session, message: message(size), ...extra },
  });
  assert.ok(!result.isError, result.content[0].text);
}

function assertNamesFile(text, size) {
  const body = message(size);
  const candidates = (text.match(/\/[^\s"'`<>()[\]]+/g) || []).map((found) => found.replace(/[.,;:]+$/, ''));
  const holds = candidates.some((file) => fs.existsSync(file) && fs.statSync(file).isFile() && fs.readFileSync(file, 'utf8') === body);
  assert.ok(holds, `no path in the text names a file holding the ${size} byte message: ${text.slice(0, 600)}`);
}

function assertPreview(text, size) {
  assert.ok(text.includes('status: done'), `no preview of the message start: ${text.slice(0, 600)}`);
  assert.ok(!text.includes(`end-of-${size}`), `the ${size} byte message was injected up to its end`);
}

function resumed(world) {
  assert.ok(fs.existsSync(world.record), 'the session was not resumed');
  const calls = fs.readFileSync(world.record, 'utf8').trim().split('\n').map((line) => JSON.parse(line));
  const call = calls.find((argv) => argv.includes('--resume'));
  assert.ok(call, `the session was not resumed: ${JSON.stringify(calls)}`);
  return call.join('\n');
}

Given(prefix + 'a machine with a stand-in claude harness', { timeout: 110000 }, function () {
  this.rel = buildRel();
  this.kvRoot = fs.mkdtempSync(path.join(os.tmpdir(), 'kv-ref-'));
  const home = path.join(this.kvRoot, 'home');
  const bin = path.join(this.kvRoot, 'bin');
  this.work = path.join(this.kvRoot, 'work');
  for (const dir of [path.join(home, '.config', 'relajo'), this.work, bin]) fs.mkdirSync(dir, { recursive: true });
  fs.writeFileSync(path.join(bin, 'claude'), fakeClaude, { mode: 0o755 });
  fs.writeFileSync(path.join(home, '.config', 'relajo', 'config.toml'),
    '[tiers.cheap]\nharness = "claude"\nmodel = "stand-in-model"\n');
  this.db = path.join(this.kvRoot, 'rel.db');
  this.record = path.join(this.kvRoot, 'claude.jsonl');
  const inherited = Object.entries(process.env).filter(([key]) => !key.startsWith('RELAJO_') && !key.startsWith('CLAUDE'));
  this.env = {
    ...Object.fromEntries(inherited),
    HOME: home,
    XDG_CONFIG_HOME: path.join(home, '.config'),
    PATH: `${bin}${path.delimiter}${process.env.PATH}`,
    FAKE_RECORD: this.record,
    RELAJO_ROLE: 'worker',
  };
});

Given(prefix + 'an idle worker session', function () {
  hook(this, 'session-start', { hook_event_name: 'SessionStart' });
  hook(this, 'stop', { hook_event_name: 'Stop' });
});

When(prefix + 'a client initializes the Relajo MCP server', function () {
  this.instructions = mcp(this, 'initialize', {}).instructions;
});

When(prefix + 'relajo_message sends it a message of {int} bytes', function (size) {
  send(this, size);
});

When(prefix + 'relajo_message wakes it with a message of {int} bytes', function (size) {
  send(this, size, { wake: true });
});

When(prefix + 'the session submits its next prompt', function () {
  const out = hook(this, 'user-prompt-submit', { hook_event_name: 'UserPromptSubmit', prompt: 'continue' });
  this.injected = JSON.parse(out).hookSpecificOutput.additionalContext;
});

Then(prefix + 'the instructions mention {string}', function (text) {
  assert.ok(this.instructions.toLowerCase().includes(text), `instructions do not mention ${text}: ${this.instructions}`);
});

Then(prefix + 'the injected context names a file holding the whole {int} byte message', function (size) {
  assertNamesFile(this.injected, size);
});

Then(prefix + 'the injected context previews the {int} byte message without its end', function (size) {
  assertPreview(this.injected, size);
});

Then(prefix + 'the injected context holds the whole {int} byte message', function (size) {
  assert.ok(this.injected.includes(message(size)), `the ${size} byte message is not injected whole`);
});

Then(prefix + 'the injected context is shorter than the {int} byte message', function (size) {
  const length = Buffer.byteLength(this.injected);
  assert.ok(length < size, `the injected context is ${length} bytes, want fewer than ${size}`);
});

Then(prefix + 'the resumed prompt names a file holding the whole {int} byte message', function (size) {
  assertNamesFile(resumed(this), size);
});

Then(prefix + 'the resumed prompt previews the {int} byte message without its end', function (size) {
  assertPreview(resumed(this), size);
});

After(function () {
  if (this.kvRoot) fs.rmSync(this.kvRoot, { recursive: true, force: true });
});
