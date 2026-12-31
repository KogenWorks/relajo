const { Given, When, Then, Before, After } = require('@cucumber/cucumber');
const assert = require('assert');
const fs = require('fs');
const os = require('os');
const path = require('path');
const { spawnSync } = require('child_process');

const tags = '@describe-worker-tiers';

Before({ tags, timeout: 600000 }, function () {
  const root = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), 'rel-describe-')));
  const world = {
    root,
    home: path.join(root, 'home'),
    bin: path.join(root, 'bin'),
    log: path.join(root, 'claude-args'),
    rel: path.join(root, 'bin', 'rel'),
  };
  this.describedTiers = world;
  fs.mkdirSync(path.join(world.home, '.config', 'relajo'), { recursive: true });
  fs.mkdirSync(world.bin);
  const built = spawnSync('go', ['build', '-o', world.rel, './cmd/rel'], { encoding: 'utf8' });
  assert.strictEqual(built.status, 0, built.stderr);
  fs.writeFileSync(path.join(world.bin, 'claude'), `#!/bin/sh
echo "$@" >> "${world.log}"
echo '{"type":"result","result":"claude answer"}'
`, { mode: 0o755 });
});

After({ tags }, function () {
  fs.rmSync(this.describedTiers.root, { recursive: true, force: true, maxRetries: 10, retryDelay: 200 });
});

function rel(world, args, input = '') {
  const env = { HOME: world.home, PATH: `${world.bin}:/usr/bin:/bin` };
  const result = spawnSync(world.rel, args, { cwd: world.root, env, encoding: 'utf8', input, timeout: 60000 });
  assert.strictEqual(result.status, 0, `rel ${args.join(' ')}: ${result.stdout}${result.stderr}`);
  return result.stdout.trim();
}

function rpc(world, method, params) {
  const reply = JSON.parse(rel(world, ['mcp'], `${JSON.stringify({ jsonrpc: '2.0', id: 1, method, params })}\n`));
  assert.ok(reply.result, JSON.stringify(reply.error));
  return reply.result;
}

function tool(world, name, args) {
  const result = rpc(world, 'tools/call', { name, arguments: args });
  assert.ok(!result.isError, result.content[0].text);
  return result.content[0].text;
}

function configure(world, cheapExtra) {
  fs.writeFileSync(path.join(world.home, '.config', 'relajo', 'config.toml'), [
    `db = "${path.join(world.root, 'relajo.db')}"`,
    '[tiers.cheap]',
    'harness = "claude"',
    'model = "stub-claude-model"',
    ...cheapExtra,
    '[tiers.deep]',
    'harness = "codex"',
    'model = "stub-codex-model"',
    'effort = "high"',
    '',
  ].join('\n'));
}

Given('a worker tier config where {string} is described as {string} and {string} has no description', function (described, description, plain) {
  assert.deepStrictEqual([described, plain], ['cheap', 'deep']);
  configure(this.describedTiers, [`description = "${description}"`]);
});

Given('a worker tier config without any description', function () {
  configure(this.describedTiers, []);
});

When('I list the MCP tools and inspect the fleet as text, JSON Lines and through MCP', { timeout: 120000 }, function () {
  const world = this.describedTiers;
  world.spawnTool = rpc(world, 'tools/list', {}).tools.find((entry) => entry.name === 'relajo_spawn');
  world.text = rel(world, ['fleet']);
  world.records = rel(world, ['fleet', '--jsonl']).split('\n').map((line) => JSON.parse(line));
  world.mcpText = tool(world, 'relajo_fleet', {});
});

function tierLine(text, name) {
  const line = text.split('\n').find((candidate) => candidate.startsWith(`  ${name} harness=`));
  assert.ok(line, `no ${name} tier line in:\n${text}`);
  return line;
}

function tierRecord(world, name) {
  const found = world.records.find((entry) => entry.type === 'tier' && entry.name === name);
  assert.ok(found, `no ${name} tier record in ${JSON.stringify(world.records)}`);
  return found;
}

Then('the spawn tool description shows {string} inline for {string} and only the name {string}', function (description, described, plain) {
  const got = this.describedTiers.spawnTool.description;
  const want = `Available tiers: ${described} (${description}), ${plain} (default cheap).`;
  assert.ok(got.includes(want), `got ${got}, want it to include ${want}`);
});

Then('the fleet text from the CLI and MCP shows {string} for {string} only', function (description, name) {
  const world = this.describedTiers;
  for (const text of [world.text, world.mcpText]) {
    const line = tierLine(text, name);
    assert.ok(line.includes(description), `got ${line}, want ${description}`);
    assert.strictEqual(text.split(description).length, 2, `got ${text}, want one ${description}`);
  }
});

Then('the fleet JSON Lines record of {string} has the description {string} and that of {string} has none', function (described, description, plain) {
  const world = this.describedTiers;
  assert.strictEqual(tierRecord(world, described).description, description);
  assert.ok(!('description' in tierRecord(world, plain)), JSON.stringify(tierRecord(world, plain)));
});

Then('the spawn tool and fleet output are the same as before descriptions existed', function () {
  const world = this.describedTiers;
  assert.ok(world.spawnTool.description.includes('Available tiers: cheap, deep (default cheap).'), world.spawnTool.description);
  assert.deepStrictEqual(world.spawnTool.inputSchema.properties.tier.enum, ['cheap', 'deep']);
  for (const text of [world.text, world.mcpText]) {
    assert.strictEqual(tierLine(text, 'cheap'), '  cheap harness=claude model=stub-claude-model effort=low capability=claude');
    assert.strictEqual(tierLine(text, 'deep'), '  deep harness=codex model=stub-codex-model effort=high capability=codex');
  }
  for (const name of ['cheap', 'deep']) {
    assert.ok(!('description' in tierRecord(world, name)), JSON.stringify(tierRecord(world, name)));
  }
});

Then('a worker spawned on tier {string} runs its configured model and reports its answer', { timeout: 120000 }, function (tier) {
  const world = this.describedTiers;
  const jobId = tool(world, 'relajo_spawn', { task: 'do the task', tier }).split('\n')[0];
  const waited = rel(world, ['job', 'wait', jobId, '--timeout', '40s']);
  assert.ok(waited.includes('claude answer'), waited);
  assert.ok(tool(world, 'relajo_status', { id: jobId }).includes(`tier=${tier}`));
  const args = fs.readFileSync(world.log, 'utf8');
  assert.ok(args.includes('--model stub-claude-model'), args);
});
