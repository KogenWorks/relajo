const assert = require('node:assert/strict');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const { execFileSync, spawnSync } = require('node:child_process');
const { Given, When, Then, After } = require('@cucumber/cucumber');

const prefix = 'redirect-native-send-message-to-relajo: ';
let builtRel;

function buildRel() {
  if (!builtRel) {
    const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'rsm-bin-'));
    builtRel = path.join(dir, 'rel');
    execFileSync('go', ['build', '-o', builtRel, './cmd/rel'], { stdio: 'pipe' });
    process.on('exit', () => fs.rmSync(dir, { recursive: true, force: true }));
  }
  return builtRel;
}

function run(world, command, args, options = {}) {
  const result = spawnSync(command, args, {
    cwd: world.work, env: { ...world.env, ...options.env }, input: options.input, encoding: 'utf8', timeout: 60000,
  });
  assert.equal(result.status, 0, `${command} ${args.join(' ')} exited ${result.status}: ${result.stdout}${result.stderr}`);
  return result.stdout.trim();
}

function rel(world, args, options) {
  return run(world, world.rel, ['--db', world.db, ...args], options);
}

function payload(world, harness, event, session, extra = {}) {
  if (harness === 'agy') {
    const names = { 'pre-invocation': 'PreInvocation', stop: 'Stop', 'pre-tool-use': 'PreToolUse' };
    return { conversationId: session, rootConversationId: session, hookEventName: names[event], cwd: world.work, ...extra };
  }
  const names = { 'user-prompt-submit': 'UserPromptSubmit', 'post-tool-use': 'PostToolUse', stop: 'Stop' };
  return { session_id: session, hook_event_name: names[event], cwd: world.work, ...extra };
}

function hook(world, harness, event, session, extra) {
  return rel(world, ['hook', 'run', event], { input: JSON.stringify(payload(world, harness, event, session, extra)) });
}

Given(prefix + 'an isolated machine with rel', { timeout: 110000 }, function () {
  this.rel = buildRel();
  this.root = fs.mkdtempSync(path.join(os.tmpdir(), 'rsm-'));
  this.home = path.join(this.root, 'home');
  this.work = path.join(this.root, 'work');
  fs.mkdirSync(this.home, { recursive: true });
  fs.mkdirSync(this.work, { recursive: true });
  this.db = path.join(this.root, 'rel.db');
  const inherited = Object.entries(process.env).filter(([key]) => !key.startsWith('RELAJO_') && !key.startsWith('CLAUDE'));
  this.env = { ...Object.fromEntries(inherited), HOME: this.home, XDG_CONFIG_HOME: path.join(this.home, '.config') };
});

function startSession(world, harness, session) {
  hook(world, harness, harness === 'agy' ? 'pre-invocation' : 'user-prompt-submit', session);
}

Given(prefix + 'a(n) {string} session {string}', function (harness, session) {
  startSession(this, harness, session);
});

Given(prefix + 'a(n) {string} session {string} with the alias {string}', function (harness, session, alias) {
  startSession(this, harness, session);
  rel(this, ['sessions', 'alias', 'set', alias, session]);
});

Given(prefix + 'the subagent {string} of conversation {string} has started', function (child, parent) {
  hook(this, 'agy', 'pre-invocation', child, { rootConversationId: parent });
});

Given(prefix + 'session {string} has spawned the child subagent {string}', function (session, name) {
  const call = { description: 'second look', prompt: 'check the diff', subagent_type: 'general-purpose', name };
  const transcript = path.join(this.root, `${session}.jsonl`);
  const entry = { type: 'assistant', message: { role: 'assistant', content: [{ type: 'tool_use', id: 'call-1', name: 'Agent', input: call }] } };
  fs.writeFileSync(transcript, `${JSON.stringify(entry)}\n`);
  this.transcripts = { ...this.transcripts, [session]: transcript };
  hook(this, 'claude', 'post-tool-use', session, { transcript_path: transcript, tool_name: 'Agent', tool_input: call, tool_response: 'started' });
});

Given(prefix + 'a queued job', function () {
  rel(this, ['capability', 'add', 'probe', '--max', '1']);
  const output = rel(this, ['job', 'add', '--capability', 'probe', '--', 'true']);
  const found = output.match(/job-[A-Za-z0-9_-]+/);
  assert.ok(found, `no job id in ${output}`);
  this.jobID = found[0];
});

Given(prefix + 'the message {string} from {string} waits for session {string}', function (text, sender, session) {
  rel(this, ['message', 'send', session, text, '--from', sender]);
});

Given(prefix + 'the message {string} with no sender waits for session {string}', function (text, session) {
  rel(this, ['message', 'send', session, text]);
});

When(prefix + 'the {string} hook {string} runs for session {string}', function (harness, event, session) {
  const extra = event === 'post-tool-use' ? { tool_name: 'Read', tool_input: {}, tool_response: 'ok' } : {};
  this.output = hook(this, harness, event, session, extra);
});

Then(prefix + 'the hook output holds {string} and {string}', function (message, hint) {
  assert.ok(this.output.includes(message), `the message was not injected: ${this.output}`);
  assert.ok(this.output.includes(hint), `the injected message has no ${hint} hint: ${this.output}`);
});

Then(prefix + 'the hook output holds {string} and no {string}', function (message, hint) {
  assert.ok(this.output.includes(message), `the message was not injected: ${this.output}`);
  assert.ok(!this.output.includes(hint), `a message with no sender got the ${hint} hint: ${this.output}`);
});

Given(prefix + 'the Claude Code hooks are installed', function () {
  rel(this, ['hook', 'install', 'claude']);
  const settings = JSON.parse(fs.readFileSync(path.join(this.work, '.claude', 'settings.local.json'), 'utf8'));
  this.claudeEntries = settings.hooks.PreToolUse;
});

Given(prefix + 'the Antigravity hooks are installed', function () {
  rel(this, ['hook', 'install', 'agy', '--global']);
  this.agyConfig = path.join(this.home, '.gemini', 'config', 'hooks.json');
});

function installedCommands(entries, toolName) {
  return (entries || [])
    .filter((entry) => !entry.matcher || entry.matcher === '*' || new RegExp(`^(?:${entry.matcher})$`).test(toolName))
    .flatMap((entry) => (entry.hooks || []).map((item) => item.command));
}

function runInstalled(world, commands, input, env) {
  return commands.map((command) => run(world, 'sh', ['-c', command], { input: JSON.stringify(input), env }));
}

When(prefix + 'session {string} with role {string} calls SendMessage to {string}', function (session, role, recipient) {
  const to = recipient === 'the queued job' ? this.jobID : recipient;
  const input = { session_id: session, transcript_path: this.transcripts?.[session], cwd: this.work, hook_event_name: 'PreToolUse', tool_name: 'SendMessage', tool_input: { to, message: 'status?' } };
  const outputs = runInstalled(this, installedCommands(this.claudeEntries, 'SendMessage'), input, { RELAJO_ROLE: role });
  this.decisions = outputs.filter(Boolean).map((output) => JSON.parse(output).hookSpecificOutput);
});

Then(prefix + 'the Claude Code call is refused pointing to {string}', function (tool) {
  const denial = this.decisions.find((decision) => decision && decision.permissionDecision === 'deny');
  assert.ok(denial, `SendMessage was not refused: ${JSON.stringify(this.decisions)}`);
  assert.ok(denial.permissionDecisionReason.includes(tool), `the refusal does not point to ${tool}: ${denial.permissionDecisionReason}`);
});

Then(prefix + 'the Claude Code call is allowed', function () {
  const denial = this.decisions.find((decision) => decision && decision.permissionDecision === 'deny');
  assert.ok(!denial, `SendMessage was refused: ${JSON.stringify(denial)}`);
});

When(prefix + 'conversation {string} rooted in {string} calls send_message to {string}', function (conversation, root, recipient) {
  const config = JSON.parse(fs.readFileSync(this.agyConfig, 'utf8'));
  const commands = Object.values(config).flatMap((events) => installedCommands(events.PreToolUse, 'send_message'));
  const input = payload(this, 'agy', 'pre-tool-use', conversation, {
    rootConversationId: root, toolCall: { name: 'send_message', args: { Recipient: recipient, Message: 'status?' } },
  });
  this.decisions = runInstalled(this, commands, input, {}).map((output) => (output ? JSON.parse(output) : {}));
});

Then(prefix + 'the Antigravity call is refused pointing to {string}', function (tool) {
  const denial = this.decisions.find((decision) => decision.decision === 'deny');
  assert.ok(denial, `send_message was not refused: ${JSON.stringify(this.decisions)}`);
  assert.ok((denial.reason || '').includes(tool), `the refusal does not point to ${tool}: ${denial.reason}`);
});

Then(prefix + 'the Antigravity call is allowed', function () {
  for (const decision of this.decisions) {
    assert.ok(!decision.decision || decision.decision === 'allow', `send_message was not allowed: ${JSON.stringify(decision)}`);
    assert.ok(!decision.hookSpecificOutput, `got a Claude Code shaped answer: ${JSON.stringify(decision)}`);
  }
});

After(function () {
  if (this.root) fs.rmSync(this.root, { recursive: true, force: true, maxRetries: 5, retryDelay: 100 });
});
