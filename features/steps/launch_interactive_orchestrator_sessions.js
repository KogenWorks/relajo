const { Given, When, Then, BeforeAll, AfterAll, After } = require('@cucumber/cucumber');
const assert = require('assert');
const fs = require('fs');
const os = require('os');
const path = require('path');
const { spawnSync } = require('child_process');

const sessionId = 'hooked-launch-session';
let buildDir;
let relBinary;

BeforeAll({ timeout: 600000 }, function () {
  buildDir = fs.mkdtempSync(path.join(os.tmpdir(), 'rel-launch-bin-'));
  relBinary = path.join(buildDir, 'rel');
  const built = spawnSync('go', ['build', '-o', relBinary, './cmd/rel'], { encoding: 'utf8' });
  assert.strictEqual(built.status, 0, built.stderr);
});

AfterAll(function () {
  fs.rmSync(buildDir, { recursive: true, force: true });
});

After(function () {
  if (this.launching) fs.rmSync(this.launching.root, { recursive: true, force: true });
});

Given('a launch machine with stub harness binaries', function () {
  const root = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), 'rel-launch-')));
  const world = { root };
  this.launching = world;
  for (const name of ['home', 'work', 'bin']) {
    world[name] = path.join(root, name);
    fs.mkdirSync(world[name]);
  }
  world.db = path.join(root, 'relajo.db');
  world.record = path.join(root, 'harness.json');
  const stub = `#!${process.execPath}
require('fs').writeFileSync(${JSON.stringify(world.record)}, JSON.stringify({ args: process.argv.slice(2), env: process.env, cwd: process.cwd() }));
`;
  for (const harness of ['claude', 'codex', 'agy']) fs.writeFileSync(path.join(world.bin, harness), stub, { mode: 0o755 });
  const inherited = Object.entries(process.env).filter(([key]) => !key.startsWith('RELAJO_') && !key.startsWith('CLAUDE'));
  world.env = { ...Object.fromEntries(inherited), HOME: world.home, PATH: `${world.bin}${path.delimiter}${process.env.PATH}` };
});

function rel(world, args) {
  const result = spawnSync(relBinary, ['--db', world.db, ...args], { cwd: world.work, env: world.env, encoding: 'utf8', input: '', timeout: 60000 });
  assert.strictEqual(result.status, 0, `${result.stdout}${result.stderr}`);
  return result.stdout;
}

function subagentsState(harness, text) {
  const disabled = {
    claude: /--disallowedTools'? '?Agent/,
    codex: /features\.multi_agent=false/,
  };
  return disabled[harness].test(text) ? 'disabled' : 'enabled';
}

When('the user previews an interactive {string} session in {string} mode', function (harness, mode) {
  const world = this.launching;
  world.harness = harness;
  world.preview = rel(world, ['sessions', 'open', harness, '--mode', mode, '--print']).trim();
});

Then('the preview sets the role {string} and native subagents are {string}', function (role, subagents) {
  const { preview, harness } = this.launching;
  assert.ok(preview.startsWith(`RELAJO_ROLE=${role} `), `got preview ${preview}, want role ${role}`);
  assert.ok(preview.split(' ').includes(harness), `got preview ${preview}, want harness ${harness}`);
  assert.strictEqual(subagentsState(harness, preview), subagents, preview);
});

Then('previewing did not run any harness', function () {
  assert.ok(!fs.existsSync(this.launching.record), 'a harness ran during a preview');
});

When('the user opens an interactive {string} session in {string} mode', function (harness, mode) {
  const world = this.launching;
  world.harness = harness;
  fs.rmSync(world.record, { force: true });
  rel(world, ['sessions', 'open', harness, '--mode', mode]);
  world.ran = JSON.parse(fs.readFileSync(world.record, 'utf8'));
});

Then('the stub harness ran interactively with role {string} and native subagents {string}', function (role, subagents) {
  const { ran, harness, work } = this.launching;
  const shown = ran.args.join(' ');
  assert.strictEqual(ran.env.RELAJO_ROLE, role);
  assert.strictEqual(ran.cwd, work);
  for (const headless of ['--print', '-p', 'exec']) assert.ok(!ran.args.includes(headless), `got headless argument ${headless} in ${shown}`);
  assert.strictEqual(subagentsState(harness, shown), subagents, shown);
});

function hookDecisions(world, toolName, toolInput) {
  const { args, env } = world.ran;
  const settings = JSON.parse(args[args.indexOf('--settings') + 1]);
  const commands = settings.hooks.PreToolUse
    .filter((entry) => new RegExp(`^(?:${entry.matcher})$`).test(toolName))
    .flatMap((entry) => entry.hooks.map((hook) => hook.command));
  const input = JSON.stringify({ session_id: sessionId, cwd: world.work, hook_event_name: 'PreToolUse', tool_name: toolName, tool_input: toolInput });
  return commands.map((command) => {
    const result = spawnSync('sh', ['-c', command], { cwd: world.work, env, encoding: 'utf8', input, timeout: 60000 });
    assert.strictEqual(result.status, 0, `${result.stdout}${result.stderr}`);
    return result.stdout.trim() ? JSON.parse(result.stdout).hookSpecificOutput : null;
  });
}

const subagentCall = { description: 'look around', prompt: 'find the bug', subagent_type: 'general-purpose' };

Then('the hooks of that session deny the native subagent tools pointing to {string}', function (tool) {
  for (const name of ['Agent', 'Task']) {
    const decisions = hookDecisions(this.launching, name, subagentCall).filter(Boolean);
    assert.strictEqual(decisions.length, 1, `got ${decisions.length} decisions for ${name}, want one denial`);
    assert.strictEqual(decisions[0].permissionDecision, 'deny');
    assert.ok(decisions[0].permissionDecisionReason.includes(tool), decisions[0].permissionDecisionReason);
  }
});

Then('the hooks of that session allow the native subagent tools', function () {
  for (const name of ['Agent', 'Task']) {
    assert.deepStrictEqual(hookDecisions(this.launching, name, subagentCall).filter(Boolean), [], name);
  }
});

Then('the hooks of that session allow the shell command {string}', function (command) {
  const decisions = hookDecisions(this.launching, 'Bash', { command });
  assert.ok(decisions.length > 0, 'no hook tracks shell commands');
  assert.deepStrictEqual(decisions.filter(Boolean), []);
});

Then('the launch machine lists the hooked session as interactive', function () {
  const line = rel(this.launching, ['sessions', 'list']).split('\n').find((entry) => entry.includes(sessionId));
  assert.ok(line && line.includes('kind=interactive'), `got ${line}, want an interactive session`);
});

When('the user previews a session start for claude', function () {
  const world = this.launching;
  world.preview = rel(world, ['sessions', 'start', 'claude', '--model', 'stub-model', '--print', '--', 'fix it']).trim();
});

Then('the preview is the headless worker command', function () {
  const { preview } = this.launching;
  assert.ok(preview.startsWith('RELAJO_ROLE=worker ENABLE_PROMPT_CACHING_1H=1 RELAJO_SESSION='), preview);
  for (const part of [' claude --print --output-format stream-json ', ' --disallowedTools Agent ', ' --permission-mode auto ', ' --model stub-model ']) {
    assert.ok(preview.includes(part), `got ${preview}, want ${part}`);
  }
  assert.ok(preview.endsWith(" 'fix it'"), preview);
});
