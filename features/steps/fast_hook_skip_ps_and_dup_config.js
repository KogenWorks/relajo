const { Given, When, Then, Before, After, BeforeAll, AfterAll } = require('@cucumber/cucumber');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const { spawn, spawnSync } = require('node:child_process');

const tags = '@fast-hook-skip-ps-and-dup-config';
const sessionId = 'fast-hook-session-1';
const peerMessage = 'please rebase before you push';
const spoolBytes = 64;
let buildDir;
let relBinary;

BeforeAll({ timeout: 600000 }, function () {
  buildDir = fs.mkdtempSync(path.join(os.tmpdir(), 'rel-fast-hook-bin-'));
  relBinary = path.join(buildDir, 'rel');
  const built = spawnSync('go', ['build', '-o', relBinary, './cmd/rel'], { encoding: 'utf8' });
  assert.equal(built.status, 0, built.stderr);
});

AfterAll(function () {
  fs.rmSync(buildDir, { recursive: true, force: true });
});

Before({ tags }, function () {
  this.fastHook = {};
});

After({ tags }, function () {
  const world = this.fastHook;
  if (world.configWriter) world.configWriter.kill('SIGKILL');
  if (world.root) fs.rmSync(world.root, { recursive: true, force: true, maxRetries: 5, retryDelay: 100 });
});

Given('a fast-hook machine', function () {
  const world = this.fastHook;
  world.root = fs.mkdtempSync(path.join(os.tmpdir(), 'rel-fast-hook-'));
  world.home = path.join(world.root, 'home');
  world.bin = path.join(world.root, 'bin');
  world.psLog = path.join(world.root, 'ps.log');
  world.db = path.join(world.root, 'relajo.db');
  world.config = path.join(world.home, '.config', 'relajo', 'config.toml');
  fs.mkdirSync(path.dirname(world.config), { recursive: true });
  fs.mkdirSync(world.bin);
  fs.writeFileSync(path.join(world.bin, 'ps'), `#!/bin/sh\necho "$*" >> '${world.psLog}'\nexec /bin/ps "$@"\n`, { mode: 0o755 });
  fs.writeFileSync(path.join(world.bin, 'claude'), `#!/bin/sh\n'${relBinary}' --db '${world.db}' hook run "$REL_HOOK"\nexit $?\n`, { mode: 0o755 });
  world.env = { PATH: `${world.bin}:/usr/bin:/bin`, HOME: world.home };
  world.launchArgs = [];
});

function hook(world, event, payload, env = {}) {
  fs.rmSync(world.psLog, { force: true });
  const result = spawnSync(path.join(world.bin, 'claude'), world.launchArgs, {
    cwd: world.root,
    env: { ...world.env, ...env, REL_HOOK: event },
    input: JSON.stringify(payload),
    encoding: 'utf8',
    timeout: 20000,
    killSignal: 'SIGKILL',
  });
  assert.equal(result.status, 0, `got exit ${result.status} signal ${result.signal} from the ${event} hook: ${result.stdout}${result.stderr}, want 0`);
  return result.stdout.trim();
}

function preTool(world, command, env) {
  const payload = { session_id: sessionId, cwd: world.root, tool_name: 'Bash', tool_input: { command } };
  world.output = hook(world, 'pre-tool-use', payload, env);
}

Given(/^a fast-hook (interactive|headless) claude session that has already run a command$/, function (launch) {
  const world = this.fastHook;
  if (launch === 'headless') world.launchArgs = ['-p', 'do it'];
  preTool(world, 'ls');
});

When('the fast-hook pre-tool hook checks {string} with the environment role {string}', function (command, role) {
  preTool(this.fastHook, command, { RELAJO_ROLE: role });
});

When('the fast-hook session runs {string}', function (command) {
  preTool(this.fastHook, command);
});

Then(/^the fast-hook command is (blocked|allowed)$/, function (verdict) {
  const { output } = this.fastHook;
  if (verdict === 'allowed') {
    assert.equal(output, '', `got ${output}, want no hook output`);
    return;
  }
  assert.ok(output, 'got no hook output, want a denial');
  const decision = JSON.parse(output).hookSpecificOutput;
  assert.equal(decision.permissionDecision, 'deny', `got ${output}, want a denial`);
});

Then('the fast-hook run scanned no processes', function () {
  const { psLog } = this.fastHook;
  const calls = fs.existsSync(psLog) ? fs.readFileSync(psLog, 'utf8') : '';
  assert.equal(calls, '', `got ps calls ${JSON.stringify(calls)}, want none`);
});

function rel(world, args) {
  const result = spawnSync(relBinary, args, { cwd: world.root, env: world.env, encoding: 'utf8', timeout: 60000 });
  assert.equal(result.status, 0, `got exit ${result.status} from rel ${args.join(' ')}: ${result.stdout}${result.stderr}, want 0`);
  return result.stdout;
}

Given('a fast-hook session with a pending message and a config that can be read only once', function () {
  const world = this.fastHook;
  const content = `db = "${world.db}"\nspool_bytes = ${spoolBytes}\n`;
  fs.writeFileSync(world.config, content);
  world.transcript = path.join(world.root, 'transcript.jsonl');
  fs.writeFileSync(world.transcript, `${JSON.stringify({ type: 'user', timestamp: new Date().toISOString(), message: { content: 'fix the flaky test' } })}\n`);
  rel(world, ['sessions', 'add', world.transcript, '--harness', 'claude', '--id', sessionId]);
  rel(world, ['message', 'send', sessionId, peerMessage]);

  const source = path.join(world.root, 'config.source');
  fs.writeFileSync(source, content);
  fs.rmSync(world.config);
  const made = spawnSync('mkfifo', [world.config], { encoding: 'utf8' });
  assert.equal(made.status, 0, made.stderr);
  world.configWriter = spawn('/bin/sh', ['-c', 'exec cat "$1" > "$2"', 'sh', source, world.config], { stdio: 'ignore' });
});

When('the fast-hook post-tool hook receives an oversized tool output', function () {
  const world = this.fastHook;
  world.toolOutput = 'x'.repeat(spoolBytes * 4);
  world.output = hook(world, 'post-tool-use', { session_id: sessionId, cwd: world.root, tool_name: 'Bash', tool_response: world.toolOutput });
});

Then('the fast-hook output is spooled unchanged and the message is delivered', function () {
  const { output, toolOutput } = this.fastHook;
  const context = JSON.parse(output).hookSpecificOutput.additionalContext;
  assert.ok(context.includes(peerMessage), `got ${context}, want the message`);
  const saved = /saved unchanged to (.+?\.out)\./.exec(context);
  assert.ok(saved, `got ${context}, want the spool path`);
  assert.equal(fs.readFileSync(saved[1], 'utf8'), toolOutput);
});

When('the fast-hook pre-compact hook runs', function () {
  const world = this.fastHook;
  hook(world, 'pre-compact', { session_id: sessionId, cwd: world.root, transcript_path: world.transcript });
});

Then('the fast-hook compaction is recorded for the session', function () {
  const world = this.fastHook;
  fs.rmSync(world.config);
  fs.writeFileSync(world.config, `db = "${world.db}"\n`);
  const session = JSON.parse(rel(world, ['sessions', 'show', sessionId]));
  assert.equal(session.compaction_count, 1, `got ${JSON.stringify(session)}, want compaction_count 1`);
});
