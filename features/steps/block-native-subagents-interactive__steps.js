const assert = require('node:assert/strict');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const { spawnSync } = require('node:child_process');
const { Given, When, Then, Before, After } = require('@cucumber/cucumber');

const prefix = 'native block: ';
const tags = '@block-native-subagents-interactive';
const sessionId = '5b0f6c1e-9a43-4d55-8a57-2f1c7c0d9e11';

function run(world, command, args, options = {}) {
  const result = spawnSync(command, args, { cwd: world.work, env: world.env, encoding: 'utf8', input: '', timeout: 60000, ...options });
  assert.equal(result.status, 0, `${command} ${args.join(' ')} exited ${result.status}: ${result.stdout}${result.stderr}`);
  return result.stdout.trim();
}

Before({ tags, timeout: 600000 }, function () {
  const root = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), 'native-block-')));
  const world = { root, rel: path.join(root, 'rel'), db: path.join(root, 'rel.db'), record: path.join(root, 'harness.json') };
  this.nativeBlock = world;
  for (const name of ['home', 'work', 'bin']) {
    world[name] = path.join(root, name);
    fs.mkdirSync(world[name]);
  }
  const built = spawnSync('go', ['build', '-o', world.rel, './cmd/rel'], { encoding: 'utf8' });
  assert.equal(built.status, 0, built.stderr);
  const inherited = Object.entries(process.env).filter(([key]) => !key.startsWith('RELAJO_') && !key.startsWith('CLAUDE') && key !== 'TMUX');
  world.env = { ...Object.fromEntries(inherited), HOME: world.home, XDG_CONFIG_HOME: path.join(world.home, '.config'), PATH: `${world.bin}${path.delimiter}${process.env.PATH}` };
});

After({ tags }, function () {
  fs.rmSync(this.nativeBlock.root, { recursive: true, force: true, maxRetries: 5, retryDelay: 100 });
});

function installGlobalHooks(world) {
  for (const harness of ['claude', 'agy']) run(world, world.rel, ['--db', world.db, 'hook', 'install', harness, '--global']);
  const read = (...parts) => JSON.parse(fs.readFileSync(path.join(world.home, ...parts), 'utf8'));
  world.entries = {
    claude: read('.claude', 'settings.json').hooks.PreToolUse,
    agy: Object.values(read('.gemini', 'config', 'hooks.json')).flatMap((events) => events.PreToolUse || []),
  };
}

function openSession(world, harness, role) {
  installGlobalHooks(world);
  world.harness = harness;
  world.hookEnv = role ? { ...world.env, RELAJO_ROLE: role } : world.env;
  fs.writeFileSync(path.join(world.bin, harness), '#!/bin/sh\nsh -c "$HOOK_COMMAND"\nexit $?\n', { mode: 0o755 });
}

Given(prefix + 'an interactive {string} session with global hooks and no role', function (harness) {
  openSession(this.nativeBlock, harness, '');
});

Given(prefix + 'an interactive {string} session with global hooks and role {string}', function (harness, role) {
  openSession(this.nativeBlock, harness, role);
});

function matching(entries, tool) {
  return entries.filter((entry) => new RegExp(`^(?:${entry.matcher})$`).test(tool));
}

function callTool(world, name, args) {
  const input = world.harness === 'agy'
    ? { conversationId: sessionId, rootConversationId: sessionId, hookEventName: 'PreToolUse', cwd: world.work, toolCall: { name, args } }
    : { session_id: sessionId, cwd: world.work, hook_event_name: 'PreToolUse', tool_name: name, tool_input: args };
  world.answers = matching(world.entries[world.harness], name)
    .flatMap((entry) => entry.hooks.map((hook) => hook.command))
    .map((command) => run(world, path.join(world.bin, world.harness), [], { env: { ...world.hookEnv, HOOK_COMMAND: command }, input: JSON.stringify(input) }))
    .filter(Boolean)
    .map((output) => JSON.parse(output));
}

When(prefix + 'it calls the tool {string}', function (tool) {
  callTool(this.nativeBlock, tool, { description: 'look around', prompt: 'find the bug' });
});

When(prefix + 'it runs the shell command {string}', function (command) {
  callTool(this.nativeBlock, 'run_command', { CommandLine: command });
});

function denials(world) {
  return world.answers.flatMap((answer) => {
    if (world.harness === 'agy') return answer.decision === 'deny' ? [answer.reason] : [];
    const output = answer.hookSpecificOutput;
    return output?.permissionDecision === 'deny' ? [output.permissionDecisionReason] : [];
  });
}

Then(prefix + 'the call is denied pointing to relajo_spawn and relajo_wait', function () {
  const reasons = denials(this.nativeBlock);
  assert.equal(reasons.length, 1, `got answers ${JSON.stringify(this.nativeBlock.answers)}, want one denial`);
  for (const tool of ['relajo_spawn', 'relajo_wait']) assert.ok(reasons[0].includes(tool), `got reason ${reasons[0]}, want ${tool}`);
});

Then(prefix + 'the call is allowed', function () {
  assert.deepEqual(denials(this.nativeBlock), []);
});

When(prefix + 'the global hooks are installed', function () {
  installGlobalHooks(this.nativeBlock);
});

Then(prefix + 'the {string} PreToolUse matchers cover {string}', function (harness, tool) {
  const entries = this.nativeBlock.entries[harness];
  assert.equal(matching(entries, tool).length, 1, `got ${JSON.stringify(entries)}, want one matcher for ${tool}`);
});

Given(prefix + 'a recorded interactive claude session named {string}', function (alias) {
  const world = this.nativeBlock;
  const stub = `#!${process.execPath}\nrequire('node:fs').writeFileSync(${JSON.stringify(world.record)}, JSON.stringify({ env: process.env }));\n`;
  fs.writeFileSync(path.join(world.bin, 'claude'), stub, { mode: 0o755 });
  const transcript = path.join(world.root, 'session.jsonl');
  const entry = { type: 'user', entrypoint: 'cli', sessionId, cwd: world.work, timestamp: new Date().toISOString(), message: { role: 'user', content: 'plan the release' } };
  fs.writeFileSync(transcript, `${JSON.stringify(entry)}\n`);
  run(world, world.rel, ['--db', world.db, 'sessions', 'add', transcript, '--harness', 'claude', '--id', sessionId]);
  run(world, world.rel, ['--db', world.db, 'sessions', 'alias', 'set', alias, sessionId]);
});

When(prefix + 'the user resumes {string}', function (alias) {
  run(this.nativeBlock, this.nativeBlock.rel, ['--db', this.nativeBlock.db, 'sessions', 'resume', alias]);
});

Then(prefix + 'the harness ran with the role {string}', function (role) {
  const ran = JSON.parse(fs.readFileSync(this.nativeBlock.record, 'utf8'));
  assert.equal(ran.env.RELAJO_ROLE, role);
});
