const { Given, When, Then, Before, After, BeforeAll, AfterAll } = require('@cucumber/cucumber');
const assert = require('assert');
const fs = require('fs');
const os = require('os');
const path = require('path');
const { spawnSync } = require('child_process');

const sessionId = 'camel-conversation-1';
const peerMessage = 'please rebase before you push';
const standingRule = 'Always run the linter before committing.';
const userPrompt = 'fix the flaky login test';
let buildDir;
let relBinary;

BeforeAll({ timeout: 600000 }, function () {
  buildDir = fs.mkdtempSync(path.join(os.tmpdir(), 'rel-camel-bin-'));
  relBinary = path.join(buildDir, 'rel');
  const built = spawnSync('go', ['build', '-o', relBinary, './cmd/rel'], { encoding: 'utf8' });
  assert.strictEqual(built.status, 0, built.stderr);
});

AfterAll(function () {
  fs.rmSync(buildDir, { recursive: true, force: true });
});

Before(function () {
  this.camelHooks = {};
});

After(function () {
  if (this.camelHooks.root) {
    fs.rmSync(this.camelHooks.root, { recursive: true, force: true, maxRetries: 5, retryDelay: 100 });
  }
});

function rel(world, args, input) {
  const result = spawnSync(relBinary, args, { cwd: world.project, env: world.env, encoding: 'utf8', input, timeout: 30000 });
  assert.strictEqual(result.status, 0, `rel ${args.join(' ')}: ${result.stdout}${result.stderr}`);
  return result.stdout.trim();
}

function hook(world, event, payload) {
  return JSON.parse(rel(world, ['hook', 'run', event], JSON.stringify(payload)));
}

function addSession(world, texts) {
  world.transcript = path.join(world.root, 'transcript.jsonl');
  const timestamp = new Date(Date.now() - 10 * 60 * 1000).toISOString();
  const lines = texts.map((content) => JSON.stringify({ type: 'user', created_at: timestamp, content }));
  fs.writeFileSync(world.transcript, lines.join('\n') + '\n');
  rel(world, ['sessions', 'add', world.transcript, '--harness', 'agy', '--id', sessionId]);
}

function camelPayload(world, event, extra) {
  return { conversationId: sessionId, hookEventName: event, transcriptPath: world.transcript, cwd: world.project, ...extra };
}

function injectedText(response) {
  assert.ok(Array.isArray(response.injectSteps) && response.injectSteps.length > 0, `got ${JSON.stringify(response)}, want injectSteps`);
  return JSON.stringify(response.injectSteps);
}

Given('an isolated machine with a project directory', function () {
  const world = this.camelHooks;
  world.root = fs.mkdtempSync(path.join(os.tmpdir(), 'rel-camel-'));
  world.home = path.join(world.root, 'home');
  world.project = path.join(world.root, 'project');
  fs.mkdirSync(world.home);
  fs.mkdirSync(world.project);
  world.env = { PATH: process.env.PATH, HOME: world.home };
});

Given('a compacted session with a standing rule and a pending peer message', function () {
  const world = this.camelHooks;
  addSession(world, [userPrompt, standingRule]);
  rel(world, ['hook', 'run', 'pre-compact'], JSON.stringify({ session_id: sessionId, transcript_path: world.transcript }));
  rel(world, ['message', 'send', sessionId, peerMessage]);
});

Given('a session with a pending peer message', function () {
  const world = this.camelHooks;
  addSession(world, [userPrompt]);
  rel(world, ['message', 'send', sessionId, peerMessage]);
});

When('the hooks for {string} are installed globally', function (harness) {
  rel(this.camelHooks, ['hook', 'install', harness, '--global']);
});

When('the hooks for {string} are installed in the project', function (harness) {
  rel(this.camelHooks, ['hook', 'install', harness]);
});

When('the pre-invocation hook receives a camelCase payload with a tool call', function () {
  const world = this.camelHooks;
  const toolCall = { id: 'call-1', name: 'run_command', args: { CommandLine: 'ls' } };
  world.response = hook(world, 'pre-invocation', camelPayload(world, 'PreInvocation', { toolCall }));
});

When('the stop hook receives a camelCase payload', function () {
  const world = this.camelHooks;
  world.response = hook(world, 'stop', camelPayload(world, 'Stop', { terminationReason: 'NO_TOOL_CALL' }));
});

function assertRunsHooks(file, events) {
  const config = fs.readFileSync(file, 'utf8');
  JSON.parse(config);
  for (const event of events) {
    assert.ok(config.includes(`hook run ${event}`), `got ${config}, want the ${event} hook`);
  }
}

Then('{string} in the user home runs the {string} and {string} hooks', function (file, first, second) {
  assertRunsHooks(path.join(this.camelHooks.home, file), [first, second]);
});

Then('{string} in the project runs the {string} and {string} hooks', function (file, first, second) {
  assertRunsHooks(path.join(this.camelHooks.project, file), [first, second]);
});

Then('the project directory is unchanged', function () {
  assert.deepStrictEqual(fs.readdirSync(this.camelHooks.project), []);
});

Then('the response has a decision and injected steps with the message and the standing rule', function () {
  const { response } = this.camelHooks;
  assert.strictEqual(response.decision, 'allow', JSON.stringify(response));
  const text = injectedText(response);
  assert.ok(text.includes(peerMessage) && text.includes(standingRule), `got ${text}, want the message and the standing rule`);
});

Then('the response has a decision, the stop summary and an injected step with the message', function () {
  const { response } = this.camelHooks;
  assert.strictEqual(response.decision, 'continue', JSON.stringify(response));
  assert.ok(response.reason.includes('Stop summary') && response.reason.includes(userPrompt), `got reason ${response.reason}, want the stop summary`);
  const text = injectedText(response);
  assert.ok(text.includes(peerMessage), `got ${text}, want the message`);
});

Then('a snake-case pre-invocation delivers the message as additional context', function () {
  const response = hook(this.camelHooks, 'pre-invocation', { conversation_id: sessionId });
  assert.strictEqual(response.hookSpecificOutput.hookEventName, 'PreInvocation');
  assert.ok(response.hookSpecificOutput.additionalContext.includes(peerMessage), JSON.stringify(response));
});
