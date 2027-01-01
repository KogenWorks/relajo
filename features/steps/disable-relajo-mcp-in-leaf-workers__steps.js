const assert = require('node:assert/strict');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const { execFileSync, spawnSync } = require('node:child_process');
const { Given, When, Then, After } = require('@cucumber/cucumber');

const prefix = 'disable-relajo-mcp-in-leaf-workers: ';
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

const fakeHarness = `#!${process.execPath}
const fs = require('node:fs');
const path = require('node:path');
const argv = process.argv.slice(2);
const record = { argv };
if (path.basename(process.argv[1]) === 'agy') {
  record.loadsMcp = true;
  record.runsCommands = true;
  const selected = argv.find((_, index) => argv[index - 1] === '--agent');
  if (selected) {
    const file = path.join(process.env.HOME, '.gemini', 'config', 'agents', selected + '.md');
    const header = fs.readFileSync(file, 'utf8').split(/^---$/m)[1];
    record.loadsMcp = !/^inheritMcp:[ ]*false[ ]*$/m.test(header);
    record.runsCommands = /^[ ]*-[ ]*run_command[ ]*$/m.test(header);
  }
}
fs.writeFileSync(process.env.FAKE_RECORD + '.tmp', JSON.stringify(record));
fs.renameSync(process.env.FAKE_RECORD + '.tmp', process.env.FAKE_RECORD);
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

function writeConfig(world, harness, kind) {
  const tier = kind === 'pool'
    ? `[tiers.cheap]\n[[tiers.cheap.candidates]]\nharness = "${harness}"\nmodel = "stand-in-model"\n`
    : `[tiers.cheap]\nharness = "${harness}"\nmodel = "stand-in-model"\n`;
  fs.writeFileSync(path.join(world.home, '.config', 'relajo', 'config.toml'), tier);
}

function record(world) {
  assert.ok(fs.existsSync(world.record), 'the stand-in harness was never started');
  return JSON.parse(fs.readFileSync(world.record, 'utf8'));
}

Given(prefix + 'a machine with stand-in harnesses', { timeout: 110000 }, function () {
  this.rel = buildRel();
  this.leafRoot = fs.mkdtempSync(path.join(os.tmpdir(), 'leaf-mcp-'));
  this.home = path.join(this.leafRoot, 'home');
  this.work = path.join(this.leafRoot, 'work');
  const bin = path.join(this.leafRoot, 'bin');
  for (const dir of [path.join(this.home, '.config', 'relajo'), this.work, bin]) fs.mkdirSync(dir, { recursive: true });
  for (const name of ['claude', 'codex', 'agy']) fs.writeFileSync(path.join(bin, name), fakeHarness, { mode: 0o755 });
  this.db = path.join(this.leafRoot, 'rel.db');
  this.record = path.join(this.leafRoot, 'record.json');
  const inherited = Object.entries(process.env).filter(([key]) => !key.startsWith('RELAJO_') && !key.startsWith('CLAUDE'));
  this.env = {
    ...Object.fromEntries(inherited),
    HOME: this.home,
    XDG_CONFIG_HOME: path.join(this.home, '.config'),
    PATH: `${bin}${path.delimiter}${process.env.PATH}`,
    FAKE_RECORD: this.record,
  };
});

function startFromShell(world, harness, ask) {
  writeConfig(world, harness, 'single');
  const flags = [];
  if (ask) {
    const help = run(world, ['sessions', 'start', '--help']);
    const flag = help.match(/^\s+(?:-\w, )?(--[\w-]*mcp[\w-]*)/m);
    assert.ok(flag, `rel sessions start offers no flag to ask for Relajo MCP:\n${help}`);
    flags.push(flag[1]);
  }
  run(world, ['sessions', 'start', harness, '--model', 'stand-in-model', ...flags, '--', 'stand-in task']);
}

When(prefix + 'a {string} worker is started from the shell without asking for Relajo MCP', { timeout: 110000 }, function (harness) {
  startFromShell(this, harness, false);
});

When(prefix + 'a {string} worker is started from the shell asking for Relajo MCP', { timeout: 110000 }, function (harness) {
  startFromShell(this, harness, true);
});

function spawnWorker(world, harness, kind, ask) {
  writeConfig(world, harness, kind);
  const args = { task: 'stand-in task', tier: 'cheap', cwd: world.work };
  if (ask) {
    const tool = mcp(world, 'tools/list', {}).tools.find((entry) => entry.name === 'relajo_spawn');
    const properties = tool.inputSchema.properties;
    const name = Object.keys(properties).find((key) => /mcp/i.test(key) && properties[key].type === 'boolean');
    assert.ok(name, `relajo_spawn offers no boolean argument to ask for Relajo MCP: ${Object.keys(properties)}`);
    args[name] = true;
  }
  const result = mcp(world, 'tools/call', { name: 'relajo_spawn', arguments: args });
  assert.ok(!result.isError, `relajo_spawn failed: ${result.content[0].text}`);
  const job = result.content[0].text.match(/job-[\w-]+/);
  assert.ok(job, `relajo_spawn returned no job id: ${result.content[0].text}`);
  run(world, ['job', 'wait', job[0], '--timeout', '45s']);
}

When(prefix + 'relajo_spawn starts a {string} worker on a {string} tier without asking for Relajo MCP', { timeout: 110000 }, function (harness, kind) {
  spawnWorker(this, harness, kind, false);
});

When(prefix + 'relajo_spawn starts a {string} worker on a {string} tier asking for Relajo MCP', { timeout: 110000 }, function (harness, kind) {
  spawnWorker(this, harness, kind, true);
});

function codexOverrides(argv) {
  return argv.filter((_, index) => argv[index - 1] === '-c' || argv[index - 1] === '--config');
}

function codexDisables(overrides) {
  return overrides.some((value) => /^mcp_servers\.relajo\.enabled\s*=\s*false$/.test(value)
    || /^mcp_servers\.relajo\s*=\s*\{.*\benabled\s*=\s*false\b/.test(value));
}

function relajoServers(argv) {
  const found = [];
  for (const value of argv) {
    try {
      const config = JSON.parse(value.trim().startsWith('{') ? value : fs.readFileSync(value, 'utf8'));
      if (config.mcpServers?.relajo) found.push(config.mcpServers.relajo);
    } catch {
      continue;
    }
  }
  return found;
}

Then(prefix + 'the {string} worker does not load Relajo MCP', function (harness) {
  const { argv, loadsMcp, runsCommands } = record(this);
  if (harness === 'agy') {
    assert.equal(loadsMcp, false, `agy still starts the Relajo MCP server: ${argv.join(' ')}`);
    assert.equal(runsCommands, true, 'the agy worker can no longer run commands');
    return;
  }
  const overrides = codexOverrides(argv);
  assert.ok(codexDisables(overrides), `codex was not told to disable Relajo MCP: ${argv.join(' ')}`);
  assert.ok(overrides.some((value) => /^mcp_servers\.relajo(\.command\s*=|\s*=\s*\{.*\bcommand\s*=)/.test(value)),
    `codex refuses a server entry without a command on a machine where relajo is not registered: ${argv.join(' ')}`);
});

Then(prefix + 'the {string} worker loads Relajo MCP', function (harness) {
  const { argv, loadsMcp, runsCommands } = record(this);
  if (harness === 'agy') {
    assert.equal(loadsMcp, true, `agy does not start the Relajo MCP server: ${argv.join(' ')}`);
    assert.equal(runsCommands, true, 'the agy worker can no longer run commands');
  } else if (harness === 'codex') {
    assert.ok(!codexDisables(codexOverrides(argv)), `codex was told to disable Relajo MCP: ${argv.join(' ')}`);
  } else {
    const [server] = relajoServers(argv);
    assert.ok(server, `claude was given no relajo server: ${argv.join(' ')}`);
    assert.equal(fs.realpathSync(server.command), fs.realpathSync(this.rel));
    assert.ok(server.args.includes('mcp'), `relajo server args: ${JSON.stringify(server.args)}`);
  }
});

After(function () {
  if (this.leafRoot) {
    fs.rmSync(this.leafRoot, { recursive: true, force: true, maxRetries: 5, retryDelay: 100 });
  }
});
