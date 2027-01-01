const { Given, When, Then, Before, After } = require('@cucumber/cucumber');
const assert = require('assert');
const fs = require('fs');
const os = require('os');
const path = require('path');
const { spawnSync } = require('child_process');

const tags = '@adopt-relajo-mcp-schema-diet';

const text = { type: 'string' };
const flag = { type: 'boolean' };
const list = { type: 'array', items: { type: 'string' } };

function objectSchema(properties, required) {
  const schema = { type: 'object', properties, additionalProperties: false };
  return required ? { ...schema, required } : schema;
}

const trimmedSchemas = {
  relajo_spawn: objectSchema({
    task: text,
    brief_file: text,
    tier: { type: 'string', enum: ['cheap', 'deep'] },
    cwd: text,
    capability: text,
    host: text,
    alias: text,
    env: { type: 'object', additionalProperties: { type: 'string' } },
    timeout: text,
  }),
  relajo_status: objectSchema({ id: text, ids: list, full: flag }),
  relajo_wait: objectSchema({ id: text, ids: list, timeout: text, any: flag, full: flag }),
  relajo_stop: objectSchema({ id: text }, ['id']),
  relajo_message: objectSchema({ session: text, message: text }, ['session', 'message']),
  relajo_sessions: objectSchema({ query: text, limit: { type: 'integer' }, refresh: flag }),
  relajo_fleet: objectSchema({ refresh: flag }),
  relajo_alias: objectSchema({ name: text, session: text }, ['name']),
};

Before({ tags, timeout: 600000 }, function () {
  const root = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), 'rel-schema-diet-')));
  const world = { root, home: path.join(root, 'home'), bin: path.join(root, 'bin'), work: path.join(root, 'work') };
  this.schemaDiet = world;
  for (const directory of [world.home, world.bin, world.work]) fs.mkdirSync(directory);
  world.rel = path.join(world.bin, 'rel');
  const built = spawnSync('go', ['build', '-o', world.rel, './cmd/rel'], { encoding: 'utf8' });
  assert.strictEqual(built.status, 0, built.stderr);
});

After({ tags }, function () {
  fs.rmSync(this.schemaDiet.root, { recursive: true, force: true, maxRetries: 10, retryDelay: 200 });
});

function exchange(world, method, params) {
  const input = `${JSON.stringify({ jsonrpc: '2.0', id: 1, method, params })}\n`;
  const result = spawnSync(world.rel, ['mcp'], { cwd: world.work, env: world.env, encoding: 'utf8', input, timeout: 60000 });
  assert.strictEqual(result.status, 0, `rel mcp: ${result.stdout}${result.stderr}`);
  const reply = JSON.parse(result.stdout.trim());
  assert.ok(reply.result, result.stdout);
  return reply.result;
}

function callSchemaTool(world, name, args) {
  const result = exchange(world, 'tools/call', { name, arguments: args });
  return { name, args, isError: result.isError, text: result.content[0].text };
}

Given('a relajo MCP client with the tiers cheap and deep', function () {
  const world = this.schemaDiet;
  const claude = '#!/bin/sh\necho \'{"type":"result","result":"schema-worker-answer"}\'\n';
  fs.writeFileSync(path.join(world.bin, 'claude'), claude, { mode: 0o755 });
  const config = path.join(world.home, '.config', 'relajo');
  fs.mkdirSync(config, { recursive: true });
  fs.writeFileSync(path.join(config, 'config.toml'), [
    `db = "${path.join(world.root, 'relajo.db')}"`,
    '[tiers.cheap]',
    'harness = "claude"',
    'model = "stub-cheap-model"',
    '[tiers.deep]',
    'harness = "claude"',
    'model = "stub-deep-model"',
    '',
  ].join('\n'));
  world.env = { HOME: world.home, PATH: `${world.bin}:/usr/bin:/bin` };
});

When('the schema client initializes and lists the tools', function () {
  const world = this.schemaDiet;
  world.server = exchange(world, 'initialize', { protocolVersion: '2024-11-05', capabilities: {}, clientInfo: { name: 'schema-client', version: '1' } });
  world.tools = exchange(world, 'tools/list', {}).tools;
});

Then('each of the 8 tools has exactly its trimmed input schema', function () {
  const world = this.schemaDiet;
  assert.ok(world.server.capabilities.tools, JSON.stringify(world.server));
  assert.deepStrictEqual(world.tools.map((tool) => tool.name), Object.keys(trimmedSchemas));
  for (const tool of world.tools) {
    assert.ok(typeof tool.description === 'string' && tool.description.length > 0, `${tool.name}: got no description`);
    assert.deepStrictEqual(tool.inputSchema, trimmedSchemas[tool.name], `${tool.name}: got ${JSON.stringify(tool.inputSchema)}`);
  }
});

When('the schema client calls every tool with arguments from its schema', { timeout: 120000 }, function () {
  const world = this.schemaDiet;
  const spawned = callSchemaTool(world, 'relajo_spawn', { task: 'summarise the ledger', cwd: world.work });
  const id = spawned.text.split('\n')[0];
  const waited = callSchemaTool(world, 'relajo_wait', { ids: [id], timeout: '60s' });
  const status = callSchemaTool(world, 'relajo_status', { id });
  const session = /session=(\S+)/.exec(status.text);
  assert.ok(session, status.text);
  world.calls = [
    spawned,
    waited,
    status,
    callSchemaTool(world, 'relajo_alias', { name: 'ledger', session: session[1] }),
    callSchemaTool(world, 'relajo_message', { session: 'ledger', message: 'check the totals' }),
    callSchemaTool(world, 'relajo_sessions', { query: 'ledger', limit: 10 }),
    callSchemaTool(world, 'relajo_fleet', {}),
    callSchemaTool(world, 'relajo_stop', { id }),
  ];
});

Then('every schema client call succeeds', function () {
  const { calls } = this.schemaDiet;
  assert.strictEqual(new Set(calls.map((call) => call.name)).size, 8);
  for (const call of calls) assert.strictEqual(call.isError, false, `${call.name}: ${call.text}`);
  assert.ok(calls[1].text.includes('schema-worker-answer'), calls[1].text);
});

Then('the schema client gets a refusal for each broken validation rule', function () {
  const world = this.schemaDiet;
  const broken = [
    ['relajo_stop', {}, 'missing required argument: id'],
    ['relajo_message', { session: 'ledger' }, 'missing required argument: message'],
    ['relajo_alias', {}, 'missing required argument: name'],
    ['relajo_spawn', { task: 'x', tier: 'unknown-tier' }, 'unknown-tier'],
    ['relajo_spawn', { task: 'x', env: { KEY: 1 } }, 'env.KEY must be a string'],
    ['relajo_status', { ids: [1] }, 'ids must be an array of non-empty strings'],
    ['relajo_sessions', { limit: 0 }, 'limit must be a positive integer'],
    ['relajo_fleet', { refresh: 'yes' }, 'refresh must be a boolean'],
    ['relajo_fleet', { colour: 'red' }, 'unknown argument "colour"'],
  ];
  for (const [name, args, want] of broken) {
    const reply = callSchemaTool(world, name, args);
    assert.ok(reply.isError && reply.text.includes(want), `${name} ${JSON.stringify(args)}: got ${reply.text}, want ${want}`);
  }
});
