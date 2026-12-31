const { Given, When, Then, Before, After, BeforeAll, AfterAll } = require('@cucumber/cucumber');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const { spawnSync } = require('node:child_process');

const tags = '@auto-detect-session-origin-and-role';
const sessionId = 'origin-session-1';
let buildDir;
let relBinary;

BeforeAll({ timeout: 600000 }, function () {
  buildDir = fs.mkdtempSync(path.join(os.tmpdir(), 'rel-origin-bin-'));
  relBinary = path.join(buildDir, 'rel');
  const built = spawnSync('go', ['build', '-o', relBinary, './cmd/rel'], { encoding: 'utf8' });
  assert.strictEqual(built.status, 0, built.stderr);
});

AfterAll(function () {
  fs.rmSync(buildDir, { recursive: true, force: true });
});

Before({ tags }, function () {
  this.sessionOrigin = {};
});

After({ tags }, function () {
  fs.rmSync(this.sessionOrigin.root, { recursive: true, force: true, maxRetries: 5, retryDelay: 100 });
});

Given('an isolated machine without a configured role', function () {
  const world = this.sessionOrigin;
  world.root = fs.mkdtempSync(path.join(os.tmpdir(), 'rel-origin-'));
  world.home = path.join(world.root, 'home');
  world.project = path.join(world.root, 'project');
  world.bin = path.join(world.root, 'bin');
  for (const dir of [world.home, world.project, world.bin]) fs.mkdirSync(dir);
  for (const harness of ['claude', 'codex', 'agy']) {
    fs.writeFileSync(path.join(world.bin, harness), `#!/bin/sh\n'${relBinary}' --db '${path.join(world.root, 'rel.db')}' "$REL_SUBCOMMAND" $REL_ARGS\nexit $?\n`, { mode: 0o755 });
  }
  world.env = { PATH: process.env.PATH, HOME: world.home };
});

function start(world, harness, { args = [], history, env = {} } = {}) {
  world.harness = harness;
  world.args = args;
  Object.assign(world.env, env);
  if (history) {
    world.transcript = path.join(world.root, 'transcript.jsonl');
    fs.writeFileSync(world.transcript, JSON.stringify(history) + '\n');
  }
}

const codexHistory = (originator, source) => ({ type: 'session_meta', payload: { originator, source } });

Given(/^a human starts an interactive (claude|codex|agy) session$/, function (harness) {
  const signals = {
    claude: { history: { type: 'user', entrypoint: 'cli', isSidechain: false }, env: { CLAUDE_CODE_ENTRYPOINT: 'cli' } },
    codex: { history: codexHistory('codex-tui', 'cli') },
    agy: {},
  };
  start(this.sessionOrigin, harness, signals[harness]);
});

Given(/^a script starts a session identified by (.+)$/, function (signal) {
  const signals = {
    'the claude print flag': ['claude', { args: ['-p', 'do it'] }],
    'claude headless history': ['claude', { history: { type: 'user', entrypoint: 'sdk-cli' } }],
    'the claude entrypoint': ['claude', { env: { CLAUDE_CODE_ENTRYPOINT: 'sdk-cli' } }],
    'codex exec history': ['codex', { history: codexHistory('codex_exec', 'exec') }],
    'codex subagent history': ['codex', { history: codexHistory('codex-tui', { subagent: 'review' }) }],
    'the agy print flag': ['agy', { args: ['--print', 'do it'] }],
  };
  assert.ok(signals[signal], `unknown signal ${signal}`);
  start(this.sessionOrigin, ...signals[signal]);
});

function rel(world, args, input) {
  const env = { ...world.env, REL_SUBCOMMAND: args[0], REL_ARGS: args.slice(1).join(' ') };
  const result = spawnSync(path.join(world.bin, world.harness), world.args, { cwd: world.project, env, input, encoding: 'utf8', timeout: 60000 });
  assert.strictEqual(result.status, 0, result.stdout + result.stderr);
  return result.stdout.trim();
}

function runCommand(world, command, extra = {}) {
  const payload = { session_id: sessionId, transcript_path: world.transcript, cwd: world.project, tool_name: 'Bash', tool_input: { command }, ...extra };
  world.output = rel(world, ['hook', 'run', 'pre-tool-use'], JSON.stringify(payload));
}

When('the session reports to rel', function () {
  const world = this.sessionOrigin;
  if (world.harness === 'agy') {
    rel(world, ['hook', 'run', 'pre-invocation'], JSON.stringify({ conversationId: sessionId, hookEventName: 'PreInvocation', cwd: world.project }));
  } else {
    runCommand(world, 'ls');
  }
});

When('a subagent of that session runs a command', function () {
  runCommand(this.sessionOrigin, 'make deploy', { agent_id: 'agent-1', agent_type: 'general-purpose' });
});

When('the session runs {string}', function (command) {
  runCommand(this.sessionOrigin, command.replaceAll('\\|', '|'));
});

Then('the session is catalogued as {string}', function (kind) {
  const shown = JSON.parse(rel(this.sessionOrigin, ['sessions', 'show', sessionId]));
  assert.strictEqual(shown.kind, kind);
});

Then('the session is guarded as a coordinator', function () {
  runCommand(this.sessionOrigin, 'make deploy');
  assertBlocked(this.sessionOrigin, '# direct');
});

Then('the session is not guarded as a coordinator', function () {
  runCommand(this.sessionOrigin, 'make deploy');
  assert.strictEqual(this.sessionOrigin.output, '');
});

Then('no session-ID file was created', function () {
  const world = this.sessionOrigin;
  const files = (dir) => fs.readdirSync(dir, { recursive: true, withFileTypes: true }).filter((entry) => entry.isFile()).map((entry) => entry.name);
  assert.deepStrictEqual(files(world.project), []);
  assert.deepStrictEqual(files(world.home).filter((name) => /session/i.test(name)), []);
});

Then('the hook allows the command', function () {
  assert.strictEqual(this.sessionOrigin.output, '');
});

function assertBlocked(world, reason) {
  assert.ok(world.output, `got no hook output, want a denial mentioning ${reason}`);
  const decision = JSON.parse(world.output).hookSpecificOutput;
  assert.strictEqual(decision.permissionDecision, 'deny');
  assert.ok(decision.permissionDecisionReason.includes(reason), `got reason ${JSON.stringify(decision.permissionDecisionReason)}, want ${reason}`);
}

Then('the hook blocks the command mentioning {string}', function (reason) {
  assertBlocked(this.sessionOrigin, reason);
});
