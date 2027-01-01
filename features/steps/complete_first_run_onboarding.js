const { Given, When, Then, Before, After, BeforeAll, AfterAll } = require('@cucumber/cucumber');
const assert = require('assert');
const fs = require('fs');
const os = require('os');
const path = require('path');
const { spawnSync } = require('child_process');

const transcriptSessionId = 'first-run-session-1';
const customConfig = 'warn_depth = 7\nmin_remaining = 0.33\n';
const relHookEvents = ['PreToolUse', 'PostToolUse', 'PreCompact', 'SessionStart', 'Stop', 'UserPromptSubmit'];
const claudeSettings = '.claude/settings.json';
const claudeMcp = '.claude.json';
const codexConfig = '.codex/config.toml';
const agyHooks = '.gemini/config/hooks.json';
const agyMcp = '.gemini/config/mcp_config.json';
const harnessFiles = [claudeSettings, claudeMcp, codexConfig, agyHooks, agyMcp];
let buildDir;
let relBinary;

BeforeAll({ timeout: 600000 }, function () {
  buildDir = fs.mkdtempSync(path.join(os.tmpdir(), 'rel-onboard-bin-'));
  relBinary = path.join(buildDir, 'rel');
  const built = spawnSync('go', ['build', '-o', relBinary, './cmd/rel'], { encoding: 'utf8' });
  assert.strictEqual(built.status, 0, built.stderr);
});

AfterAll(function () {
  fs.rmSync(buildDir, { recursive: true, force: true });
});

Before(function () {
  this.firstRun = {};
});

After(function () {
  if (this.firstRun.root) {
    fs.rmSync(this.firstRun.root, { recursive: true, force: true, maxRetries: 5, retryDelay: 100 });
  }
});

function homeFile(world, relative) {
  return path.join(world.home, relative);
}

function writeHomeFile(world, relative, content) {
  const file = homeFile(world, relative);
  fs.mkdirSync(path.dirname(file), { recursive: true });
  fs.writeFileSync(file, content);
}

function readHomeFile(world, relative) {
  return fs.readFileSync(homeFile(world, relative), 'utf8');
}

function readHomeJSON(world, relative) {
  return JSON.parse(readHomeFile(world, relative));
}

function snapshot(directory, prefix = '') {
  const entries = {};
  for (const name of fs.readdirSync(directory).sort()) {
    const full = path.join(directory, name);
    const relative = path.join(prefix, name);
    if (fs.statSync(full).isDirectory()) {
      entries[`${relative}/`] = '';
      Object.assign(entries, snapshot(full, relative));
    } else {
      entries[relative] = fs.readFileSync(full).toString('base64');
    }
  }
  return entries;
}

function backupsOf(world, relative) {
  const directory = path.dirname(homeFile(world, relative));
  const name = path.basename(relative);
  return fs.readdirSync(directory).filter((entry) => entry.startsWith(`${name}.`)).map((entry) => path.join(directory, entry));
}

function runRel(world, args) {
  return spawnSync(relBinary, args, { cwd: world.work, env: world.env, encoding: 'utf8', input: '', timeout: 60000 });
}

function output(world) {
  return `${world.result.stdout}${world.result.stderr}`;
}

Given('a clean first-run machine with the harnesses {string}', function (names) {
  const world = this.firstRun;
  world.root = fs.mkdtempSync(path.join(os.tmpdir(), 'rel-onboard-'));
  world.home = path.join(world.root, 'home');
  world.work = path.join(world.root, 'work');
  const bin = path.join(world.root, 'bin');
  for (const directory of [world.home, world.work, bin]) fs.mkdirSync(directory);
  for (const name of names.split(', ')) {
    fs.writeFileSync(path.join(bin, name), `#!/bin/sh\necho "${name} 1.0.0"\n`, { mode: 0o755 });
  }
  world.env = { PATH: `${bin}:/usr/bin:/bin:/usr/sbin:/sbin`, HOME: world.home };
});

Given('existing unrelated harness hooks and MCP servers', function () {
  const world = this.firstRun;
  const otherHook = { type: 'command', command: 'othertool hook run stop' };
  writeHomeFile(world, claudeSettings, JSON.stringify({
    permissions: { allow: ['Read'] },
    hooks: { Stop: [{ hooks: [otherHook] }], PreToolUse: [{ matcher: 'Edit', hooks: [{ type: 'command', command: 'echo keep-me' }] }] },
  }));
  writeHomeFile(world, claudeMcp, JSON.stringify({ numStartups: 3, mcpServers: { other: { type: 'stdio', command: 'other-server', args: ['x'] } } }));
  writeHomeFile(world, codexConfig, 'model = "keep-model"\n\n[mcp_servers.other]\ncommand = "other-server"\n');
  writeHomeFile(world, agyHooks, JSON.stringify({ othertool: { Stop: [otherHook] } }));
  writeHomeFile(world, agyMcp, JSON.stringify({ mcpServers: { other: { command: 'other-server' } } }));
  world.original = Object.fromEntries(harnessFiles.map((file) => [file, readHomeFile(world, file)]));
});

Given('a recorded harness transcript', function () {
  const timestamp = new Date(Date.now() - 10 * 60 * 1000).toISOString();
  const lines = ['fix the login page', 'now add a test'].map((content) => JSON.stringify({ type: 'user', timestamp, message: { role: 'user', content } }));
  writeHomeFile(this.firstRun, `.claude/projects/demo/${transcriptSessionId}.jsonl`, `${lines.join('\n')}\n`);
});

Given('a customized Relajo configuration', function () {
  writeHomeFile(this.firstRun, '.config/relajo/config.toml', customConfig);
});

When('the user runs {string}', function (line) {
  const world = this.firstRun;
  const args = line.split(' ').slice(1);
  if (args.includes('--dry-run')) world.before = snapshot(world.home);
  world.result = runRel(world, args);
});

When('the harness files are remembered', function () {
  this.firstRun.remembered = snapshot(this.firstRun.home);
});

Then('the setup command succeeds', function () {
  assert.strictEqual(this.firstRun.result.status, 0, output(this.firstRun));
});

function overviewAndHelp(world) {
  return { overview: fs.readFileSync('README.md', 'utf8'), help: output(world) };
}

Then('the project overview and the help describe AI agent sessions across harnesses and machines', function () {
  for (const [name, text] of Object.entries(overviewAndHelp(this.firstRun))) {
    const flat = text.replace(/\s+/g, ' ');
    assert.ok(/AI agent sessions/.test(flat), `${name}: got ${flat}, want AI agent sessions`);
    assert.ok(/harnesses/.test(flat) && /machines/.test(flat), `${name}: got ${flat}, want harnesses and machines`);
    assert.ok(!/coding agent sessions|nothing to install|not ready for use/i.test(flat), `${name}: got outdated wording in ${flat}`);
  }
});

Then('the project overview and the help carry an early-stage caveat', function () {
  for (const [name, text] of Object.entries(overviewAndHelp(this.firstRun))) {
    assert.ok(/early[- ]stage/i.test(text), `${name}: got ${text}, want an early-stage caveat`);
  }
});

Then('the project overview and the help show the 3-step quickstart', function () {
  for (const [name, text] of Object.entries(overviewAndHelp(this.firstRun))) {
    for (const step of ['sh scripts/install.sh', 'rel init', 'rel sessions list']) {
      assert.ok(text.includes(step), `${name}: got ${text}, want ${step}`);
    }
  }
});

Then('the output plans configuration, hook, MCP and scan actions', function () {
  const text = output(this.firstRun);
  for (const planned of [/config\.toml/, /settings\.json/, /hooks\.json/, /\.claude\.json/, /config\.toml.*\n|codex/, /mcp_config\.json/, /would scan/]) {
    assert.ok(planned.test(text), `got ${text}, want ${planned}`);
  }
});

Then('no file in the home directory was created or changed', function () {
  assert.deepStrictEqual(snapshot(this.firstRun.home), this.firstRun.before);
});

Then('safe default configuration and host probe results are written', function () {
  const config = readHomeFile(this.firstRun, '.config/relajo/config.toml');
  assert.ok(/warn_depth = \d+/.test(config) && !/allow_bypass\s*=\s*true/.test(config), `got ${config}, want safe defaults`);
  const text = output(this.firstRun);
  assert.ok(/agent_clis=agy,claude,codex/.test(text), `got ${text}, want the probed harnesses`);
});

Then('every modified harness config has a backup of its earlier content', function () {
  const world = this.firstRun;
  for (const file of harnessFiles) {
    const contents = backupsOf(world, file).map((backup) => fs.readFileSync(backup, 'utf8'));
    assert.deepStrictEqual(contents, [world.original[file]], `${file}: got backups ${JSON.stringify(contents)}, want one of the earlier content`);
  }
});

function occurrences(text, needle) {
  return text.split(needle).length - 1;
}

function assertWiredOnce(world) {
  const claude = readHomeJSON(world, claudeSettings);
  for (const event of relHookEvents) {
    const commands = (claude.hooks[event] || []).flatMap((entry) => entry.hooks.map((hook) => hook.command));
    const own = commands.filter((command) => command.startsWith(relBinary) || command.includes('/rel hook run '));
    assert.strictEqual(own.length, 1, `claude ${event}: got ${JSON.stringify(commands)}, want one Relajo hook`);
  }
  const agy = readHomeJSON(world, agyHooks);
  assert.strictEqual(agy.relajo.PreInvocation.length, 1);
  assert.strictEqual(agy.relajo.Stop.length, 1);
  for (const file of [claudeMcp, agyMcp]) {
    const server = readHomeJSON(world, file).mcpServers.relajo;
    assert.ok(server.command.endsWith('/rel') && server.args.includes('mcp'), `${file}: got ${JSON.stringify(server)}, want rel mcp`);
  }
  const codex = readHomeFile(world, codexConfig);
  assert.strictEqual(occurrences(codex, '[mcp_servers.relajo]'), 1, `got ${codex}, want one Relajo server`);
}

Then('Relajo hooks and the Relajo MCP server are wired for the detected harnesses', function () {
  assertWiredOnce(this.firstRun);
});

Then('each Relajo hook and MCP server is registered exactly once', function () {
  assertWiredOnce(this.firstRun);
});

Then('all unrelated hooks and MCP servers are preserved', function () {
  const world = this.firstRun;
  const claude = readHomeJSON(world, claudeSettings);
  assert.deepStrictEqual(claude.permissions, { allow: ['Read'] });
  assert.ok(JSON.stringify(claude.hooks.Stop).includes('othertool hook run stop'), JSON.stringify(claude.hooks.Stop));
  assert.ok(JSON.stringify(claude.hooks.PreToolUse).includes('echo keep-me'), JSON.stringify(claude.hooks.PreToolUse));
  const claudeServers = readHomeJSON(world, claudeMcp);
  assert.strictEqual(claudeServers.numStartups, 3);
  assert.deepStrictEqual(claudeServers.mcpServers.other, { type: 'stdio', command: 'other-server', args: ['x'] });
  assert.strictEqual(readHomeJSON(world, agyHooks).othertool.Stop[0].command, 'othertool hook run stop');
  assert.deepStrictEqual(readHomeJSON(world, agyMcp).mcpServers.other, { command: 'other-server' });
  assert.ok(readHomeFile(world, codexConfig).startsWith(world.original[codexConfig]), 'codex config lost earlier content');
});

Then('the recorded session is indexed', function () {
  const listed = runRel(this.firstRun, ['sessions', 'list']);
  assert.strictEqual(listed.status, 0, listed.stderr);
  assert.ok(listed.stdout.includes(transcriptSessionId), `got ${listed.stdout}, want ${transcriptSessionId}`);
});

Then('the output has a passing readiness summary', function () {
  const text = output(this.firstRun);
  assert.ok(/ready:0:0: note: pass/.test(text), `got ${text}, want a passing readiness line`);
});

Then('the harness files and backups did not change', function () {
  const world = this.firstRun;
  const relevant = (entries) => Object.fromEntries(Object.entries(entries).filter(([name]) => /^\.(claude|codex|gemini)/.test(name) && !name.endsWith('/')));
  assert.deepStrictEqual(relevant(snapshot(world.home)), relevant(world.remembered));
});

Then('the customized Relajo configuration is unchanged', function () {
  assert.strictEqual(readHomeFile(this.firstRun, '.config/relajo/config.toml'), customConfig);
});

Then('the output marks {string} and {string} as not detected', function (first, second) {
  const text = output(this.firstRun);
  for (const name of [first, second]) {
    assert.ok(new RegExp(`${name}:0:0: note: not detected`).test(text), `got ${text}, want ${name} not detected`);
  }
});

Then('nothing was created for codex or agy', function () {
  for (const directory of ['.codex', '.gemini']) {
    assert.ok(!fs.existsSync(homeFile(this.firstRun, directory)), `${directory} was created`);
  }
});
