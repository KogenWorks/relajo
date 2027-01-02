const assert = require('node:assert/strict');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const { execFileSync, spawnSync } = require('node:child_process');
const { Given, When, Then, After } = require('@cucumber/cucumber');

const prefix = 'per-agent-worker-profiles: ';
let builtRel;

function buildRel() {
  if (!builtRel) {
    const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'rel-profiles-bin-'));
    builtRel = path.join(dir, 'rel');
    execFileSync('go', ['build', '-o', builtRel, './cmd/rel'], { stdio: 'pipe' });
    process.on('exit', () => fs.rmSync(dir, { recursive: true, force: true }));
  }
  return builtRel;
}

const fakeClaude = `#!${process.execPath}
const fs = require('node:fs');
fs.writeFileSync(process.env.FAKE_RECORD + '.tmp', JSON.stringify(process.argv.slice(2)));
fs.renameSync(process.env.FAKE_RECORD + '.tmp', process.env.FAKE_RECORD);
`;

const config = `[tiers.cheap]
harness = "claude"
model = "claude-haiku-4-5"

[[tiers.mixed.candidates]]
harness = "codex"
model = "stand-in-model"

[[tiers.mixed.candidates]]
harness = "claude"
model = "claude-haiku-4-5"

[profiles.reviewer]
tools = ["Read", "Bash"]
disallowed_tools = ["Edit", "Write"]
mcp = "none"
skills = false

[profiles.minimal]
system_prompt = "Answer the task."
tools = []
mcp = "none"
skills = false
setting_sources = []
`;

function rel(world, args, input) {
  return spawnSync(world.profiles.rel, ['--db', world.profiles.db, ...args], {
    cwd: world.profiles.work, env: world.profiles.env, input, encoding: 'utf8', timeout: 60000,
  });
}

function relOk(world, args, input) {
  const result = rel(world, args, input);
  assert.equal(result.status, 0, `rel ${args.join(' ')} exited ${result.status}: ${result.stdout}${result.stderr}`);
  return result.stdout;
}

function spawnTool(world, profile, tier) {
  const request = JSON.stringify({
    jsonrpc: '2.0', id: 1, method: 'tools/call',
    params: { name: 'relajo_spawn', arguments: { task: 'stand-in task', tier, profile, cwd: world.profiles.work } },
  });
  return JSON.parse(relOk(world, ['mcp'], `${request}\n`).trim().split('\n')[0]).result;
}

const startArgs = (profile, ...extra) => ['sessions', 'start', 'claude', '--profile', profile, ...extra, '--', 'stand-in task'];

Given(prefix + 'a machine with stand-in harnesses and configured profiles', { timeout: 110000 }, function () {
  const root = fs.mkdtempSync(path.join(os.tmpdir(), 'profiles-'));
  const home = path.join(root, 'home');
  const work = path.join(root, 'work');
  const bin = path.join(root, 'bin');
  for (const dir of [path.join(home, '.config', 'relajo'), work, bin]) fs.mkdirSync(dir, { recursive: true });
  for (const name of ['claude', 'codex']) fs.writeFileSync(path.join(bin, name), fakeClaude, { mode: 0o755 });
  fs.writeFileSync(path.join(home, '.config', 'relajo', 'config.toml'), config);
  const inherited = Object.entries(process.env).filter(([key]) => !key.startsWith('RELAJO_') && !key.startsWith('CLAUDE'));
  const record = path.join(root, 'record.json');
  this.profiles = {
    root, work, record, rel: buildRel(), db: path.join(root, 'rel.db'),
    env: {
      ...Object.fromEntries(inherited),
      HOME: home,
      XDG_CONFIG_HOME: path.join(home, '.config'),
      PATH: `${bin}${path.delimiter}${process.env.PATH}`,
      FAKE_RECORD: record,
    },
  };
});

function waitForSpawned(world, result) {
  assert.ok(!result.isError, `relajo_spawn failed: ${result.content[0].text}`);
  const job = result.content[0].text.match(/job-[\w-]+/);
  assert.ok(job, `relajo_spawn returned no job id: ${result.content[0].text}`);
  relOk(world, ['job', 'wait', job[0], '--timeout', '45s']);
}

When(prefix + 'a claude worker is started with profile {string} through rel sessions start', { timeout: 110000 }, function (profile) {
  relOk(this, startArgs(profile));
});

When(prefix + 'a claude worker is started with profile {string} through relajo_spawn', { timeout: 110000 }, function (profile) {
  waitForSpawned(this, spawnTool(this, profile, 'cheap'));
});

When(prefix + 'a claude worker is started with profile {string} through relajo_spawn on pool', { timeout: 110000 }, function (profile) {
  waitForSpawned(this, spawnTool(this, profile, 'mixed'));
});

function refusal(world, args) {
  const result = rel(world, args);
  world.profiles.refusal = { refused: result.status !== 0, text: result.stdout + result.stderr };
}

When(prefix + 'a claude worker is requested with profile {string} through rel sessions start', { timeout: 110000 }, function (profile) {
  refusal(this, startArgs(profile));
});

When(prefix + 'a claude worker is requested with profile {string} through rel sessions start --background', { timeout: 110000 }, function (profile) {
  refusal(this, startArgs(profile, '--background'));
});

When(prefix + 'a claude worker is requested with profile {string} through relajo_spawn', { timeout: 110000 }, function (profile) {
  const result = spawnTool(this, profile, 'cheap');
  this.profiles.refusal = { refused: Boolean(result.isError), text: result.content[0].text };
});

Then(prefix + 'the request is refused naming {string}', function (profile) {
  const { refused, text } = this.profiles.refusal;
  assert.ok(refused, `the request was accepted: ${text}`);
  assert.ok(text.includes('unknown profile') && text.includes(profile), `refusal does not name the profile: ${text}`);
});

Then(prefix + 'no worker was launched or queued', function () {
  assert.ok(!fs.existsSync(this.profiles.record), 'a worker was launched');
  const jobs = relOk(this, ['job', 'list']);
  assert.doesNotMatch(jobs, /job-[\w-]+/, `a job was queued: ${jobs}`);
});

function argv(world) {
  assert.ok(fs.existsSync(world.profiles.record), 'the stand-in claude was never started');
  return JSON.parse(fs.readFileSync(world.profiles.record, 'utf8'));
}

function flagValue(world, flag) {
  const args = argv(world);
  const index = args.indexOf(flag);
  assert.ok(index >= 0, `claude got no ${flag}: ${JSON.stringify(args)}`);
  return args[index + 1];
}

Then(prefix + 'claude got {string} with exactly {string}', function (flag, value) {
  assert.equal(flagValue(this, flag), value);
});

Then(prefix + 'claude got {string} including {string}', function (flag, values) {
  const got = flagValue(this, flag).split(/[ ,]+/);
  for (const value of values.split(',')) assert.ok(got.includes(value), `${flag} got ${got}, want ${value} included`);
});

Then(prefix + 'claude got the switch {string}', function (flag) {
  assert.ok(argv(this).includes(flag), `claude got no ${flag}: ${JSON.stringify(argv(this))}`);
});

Then(prefix + 'claude got no MCP server', function () {
  assert.ok(!argv(this).includes('--mcp-config'), `claude was given an MCP server: ${JSON.stringify(argv(this))}`);
});

After(function () {
  if (this.profiles) {
    fs.rmSync(this.profiles.root, { recursive: true, force: true, maxRetries: 5, retryDelay: 100 });
  }
});
