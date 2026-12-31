const { Given, When, Then, Before, After, BeforeAll, AfterAll } = require('@cucumber/cucumber');
const assert = require('assert');
const fs = require('fs');
const os = require('os');
const path = require('path');
const { spawnSync } = require('child_process');

const sessionId = 'strict-conversation-1';
const peerMessage = 'please rebase before you push';
let buildDir;
let relBinary;

BeforeAll({ timeout: 600000 }, function () {
  buildDir = fs.mkdtempSync(path.join(os.tmpdir(), 'rel-strict-bin-'));
  relBinary = path.join(buildDir, 'rel');
  const built = spawnSync('go', ['build', '-o', relBinary, './cmd/rel'], { encoding: 'utf8' });
  assert.strictEqual(built.status, 0, built.stderr);
});

AfterAll(function () {
  fs.rmSync(buildDir, { recursive: true, force: true });
});

Before(function () {
  this.strictHooks = {};
});

After(function () {
  if (this.strictHooks.root) {
    fs.rmSync(this.strictHooks.root, { recursive: true, force: true, maxRetries: 5, retryDelay: 100 });
  }
});

function rel(world, args, input) {
  const result = spawnSync(relBinary, args, { cwd: world.project, env: world.env, encoding: 'utf8', input, timeout: 30000 });
  assert.strictEqual(result.status, 0, `rel ${args.join(' ')}: ${result.stdout}${result.stderr}`);
  return result.stdout.trim();
}

function readHomeJson(world, file) {
  return JSON.parse(fs.readFileSync(path.join(world.home, file), 'utf8'));
}

Given('a fresh strict hook machine', function () {
  const world = this.strictHooks;
  world.root = fs.mkdtempSync(path.join(os.tmpdir(), 'rel-strict-'));
  world.home = path.join(world.root, 'home');
  world.project = path.join(world.root, 'project');
  fs.mkdirSync(world.home);
  fs.mkdirSync(world.project);
  world.env = { PATH: process.env.PATH, HOME: world.home };
});

Given('a strict host session with a pending message', function () {
  const world = this.strictHooks;
  world.transcript = path.join(world.root, 'transcript.jsonl');
  const timestamp = new Date(Date.now() - 10 * 60 * 1000).toISOString();
  fs.writeFileSync(world.transcript, JSON.stringify({ type: 'user', created_at: timestamp, content: 'fix the login test' }) + '\n');
  rel(world, ['sessions', 'add', world.transcript, '--harness', 'agy', '--id', sessionId]);
  rel(world, ['message', 'send', sessionId, peerMessage]);
});

When('the strict host hooks are installed globally', function () {
  rel(this.strictHooks, ['hook', 'install', 'agy', '--global']);
});

When('the {string} hooks are installed globally on the strict hook machine', function (host) {
  rel(this.strictHooks, ['hook', 'install', host, '--global']);
});

When('the strict host sends a {string} event to {string}', function (hookEventName, event) {
  const world = this.strictHooks;
  const payload = { conversationId: sessionId, hookEventName, transcriptPath: world.transcript, cwd: world.project };
  world.response = JSON.parse(rel(world, ['hook', 'run', event], JSON.stringify(payload)));
});

Then('the strict host configuration has a named hook with flat {string} and {string} arrays', function (first, second) {
  const config = readHomeJson(this.strictHooks, '.gemini/config/hooks.json');
  const shown = JSON.stringify(config);
  const names = Object.keys(config);
  assert.strictEqual(names.length, 1, `got ${shown}, want one named hook`);
  const spec = config[names[0]];
  assert.deepStrictEqual(Object.keys(spec).sort(), [first, second], shown);
  for (const [event, subcommand] of [[first, 'pre-invocation'], [second, 'stop']]) {
    assert.ok(Array.isArray(spec[event]) && spec[event].length === 1, `got ${shown}, want a flat ${event} array`);
    const handler = spec[event][0];
    assert.deepStrictEqual(Object.keys(handler).sort(), ['command', 'type'], shown);
    assert.strictEqual(handler.type, 'command', shown);
    assert.ok(handler.command.endsWith(`hook run ${subcommand}`), shown);
  }
});

Then('the response has only injected steps and termination behavior, carrying the message', function () {
  const { response } = this.strictHooks;
  const shown = JSON.stringify(response);
  assert.deepStrictEqual(Object.keys(response).sort(), ['injectSteps', 'terminationBehavior'], shown);
  assert.strictEqual(response.terminationBehavior, '', shown);
  assert.ok(JSON.stringify(response.injectSteps).includes(peerMessage), shown);
});

Then('the response has only a continue decision and a reason carrying the message', function () {
  const { response } = this.strictHooks;
  const shown = JSON.stringify(response);
  assert.deepStrictEqual(Object.keys(response).sort(), ['decision', 'reason'], shown);
  assert.strictEqual(response.decision, 'continue', shown);
  assert.ok(response.reason.includes(peerMessage) && response.reason.includes('Stop summary'), shown);
});

Then('the other host configuration keeps matcher entries under {string}', function (key) {
  const config = readHomeJson(this.strictHooks, '.claude/settings.json');
  assert.deepStrictEqual(Object.keys(config), [key]);
  assert.strictEqual(config[key].PreToolUse[0].matcher, 'Bash', JSON.stringify(config));
  assert.ok(Array.isArray(config[key].Stop[0].hooks), JSON.stringify(config));
});

Then('a snake-case pre-invocation on the strict hook machine returns additional context with the message', function () {
  const response = JSON.parse(rel(this.strictHooks, ['hook', 'run', 'pre-invocation'], JSON.stringify({ conversation_id: sessionId })));
  assert.deepStrictEqual(Object.keys(response), ['hookSpecificOutput']);
  assert.strictEqual(response.hookSpecificOutput.hookEventName, 'PreInvocation');
  assert.ok(response.hookSpecificOutput.additionalContext.includes(peerMessage), JSON.stringify(response));
});
