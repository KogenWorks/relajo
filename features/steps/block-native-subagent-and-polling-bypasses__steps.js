const assert = require('node:assert/strict');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const { spawnSync } = require('node:child_process');
const { Given, When, Then, Before, After } = require('@cucumber/cucumber');

const prefix = 'bypass guard: ';
const tags = '@block-native-subagent-and-polling-bypasses';
const sessionId = 'bypass-guard-conversation';

function run(world, command, args, options = {}) {
  const result = spawnSync(command, args, { cwd: world.work, env: world.env, encoding: 'utf8', timeout: 60000, ...options });
  assert.equal(result.status, 0, `${command} ${args.join(' ')} exited ${result.status}: ${result.stdout}${result.stderr}`);
  return result.stdout.trim();
}

Before({ tags, timeout: 600000 }, function () {
  const root = fs.mkdtempSync(path.join(os.tmpdir(), 'bypass-guard-'));
  const world = { root, home: path.join(root, 'home'), work: path.join(root, 'work'), rel: path.join(root, 'rel'), db: path.join(root, 'rel.db') };
  this.bypassGuard = world;
  fs.mkdirSync(world.home);
  fs.mkdirSync(world.work);
  const built = spawnSync('go', ['build', '-o', world.rel, './cmd/rel'], { encoding: 'utf8' });
  assert.equal(built.status, 0, built.stderr);
  const inherited = Object.entries(process.env).filter(([key]) => !key.startsWith('RELAJO_') && !key.startsWith('CLAUDE') && key !== 'TMUX');
  world.env = { ...Object.fromEntries(inherited), HOME: world.home, XDG_CONFIG_HOME: path.join(world.home, '.config') };
});

After({ tags }, function () {
  fs.rmSync(this.bypassGuard.root, { recursive: true, force: true, maxRetries: 5, retryDelay: 100 });
});

function launchClaude(world, mode) {
  const bin = path.join(world.root, 'bin');
  const record = path.join(world.root, 'launch.json');
  fs.mkdirSync(bin);
  const stub = `#!${process.execPath}\nrequire('node:fs').writeFileSync(${JSON.stringify(record)}, JSON.stringify({ args: process.argv.slice(2), env: process.env }));\n`;
  fs.writeFileSync(path.join(bin, 'claude'), stub, { mode: 0o755 });
  run(world, world.rel, ['--db', world.db, 'sessions', 'open', 'claude', '--mode', mode], {
    env: { ...world.env, PATH: `${bin}${path.delimiter}${world.env.PATH}` },
  });
  const launched = JSON.parse(fs.readFileSync(record, 'utf8'));
  const settings = JSON.parse(launched.args[launched.args.indexOf('--settings') + 1]);
  world.hookEnv = launched.env;
  world.entries = settings.hooks.PreToolUse;
}

function openAgy(world, mode) {
  run(world, world.rel, ['--db', world.db, 'hook', 'install', 'agy', '--global']);
  const config = JSON.parse(fs.readFileSync(path.join(world.home, '.gemini', 'config', 'hooks.json'), 'utf8'));
  world.hookEnv = { ...world.env, RELAJO_ROLE: mode };
  world.entries = Object.values(config).flatMap((events) => events.PreToolUse || []);
}

Given(prefix + 'an interactive {string} session in {string} mode', function (harness, mode) {
  const world = this.bypassGuard;
  world.harness = harness;
  if (harness === 'claude') launchClaude(world, mode);
  else openAgy(world, mode);
});

function callTool(world, name, args) {
  const input = world.harness === 'agy'
    ? { conversationId: sessionId, rootConversationId: sessionId, hookEventName: 'PreToolUse', cwd: world.work, toolCall: { name, args } }
    : { session_id: sessionId, cwd: world.work, hook_event_name: 'PreToolUse', tool_name: name, tool_input: args };
  world.answers = world.entries
    .filter((entry) => new RegExp(`^(?:${entry.matcher})$`).test(name))
    .flatMap((entry) => entry.hooks.map((hook) => hook.command))
    .map((command) => run(world, 'sh', ['-c', command], { env: world.hookEnv, input: JSON.stringify(input) }))
    .filter(Boolean)
    .map((output) => JSON.parse(output));
}

When(prefix + 'the session calls the native subagent tool {string}', function (tool) {
  callTool(this.bypassGuard, tool, { description: 'look around', prompt: 'find the bug' });
});

When(prefix + 'the session runs the shell command:', function (command) {
  const world = this.bypassGuard;
  if (world.harness === 'agy') callTool(world, 'run_command', { CommandLine: command });
  else callTool(world, 'Bash', { command });
});

function denials(world) {
  return world.answers.flatMap((answer) => {
    if (world.harness === 'agy') return answer.decision === 'deny' ? [answer.reason] : [];
    const output = answer.hookSpecificOutput;
    return output?.permissionDecision === 'deny' ? [output.permissionDecisionReason] : [];
  });
}

Then(prefix + 'the call is blocked pointing to relajo_spawn and relajo_wait', function () {
  const reasons = denials(this.bypassGuard);
  assert.equal(reasons.length, 1, `got answers ${JSON.stringify(this.bypassGuard.answers)}, want one denial`);
  for (const tool of ['relajo_spawn', 'relajo_wait']) {
    assert.ok(reasons[0].includes(tool), `got reason ${reasons[0]}, want ${tool}`);
  }
});

Then(prefix + 'the call is allowed', function () {
  assert.deepEqual(denials(this.bypassGuard), []);
});
