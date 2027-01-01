const { Given, When, Then, Before, After } = require('@cucumber/cucumber');
const assert = require('assert');
const fs = require('fs');
const os = require('os');
const path = require('path');
const { spawnSync } = require('child_process');

const tags = '@compact-mcp-tool-schemas';

const expectedTools = [
  { name: 'relajo_spawn', required: [] },
  { name: 'relajo_status', required: [] },
  { name: 'relajo_wait', required: [] },
  { name: 'relajo_stop', required: ['id'] },
  { name: 'relajo_message', required: ['session', 'message'] },
  { name: 'relajo_sessions', required: [] },
  { name: 'relajo_fleet', required: [] },
  { name: 'relajo_alias', required: ['name'] },
];

Before({ tags, timeout: 600000 }, function () {
  const root = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), 'rel-mcp-compact-')));
  const world = {
    root,
    home: path.join(root, 'home'),
    bin: path.join(root, 'bin'),
    rel: path.join(root, 'bin', 'rel'),
    rawBytes: 0,
    tools: [],
  };
  this.compactMcpToolSchemas = world;
  fs.mkdirSync(path.join(world.home, '.config', 'relajo'), { recursive: true });
  fs.mkdirSync(world.bin);
  const built = spawnSync('go', ['build', '-o', world.rel, './cmd/rel'], { encoding: 'utf8' });
  assert.strictEqual(built.status, 0, built.stderr);
});

After({ tags }, function () {
  fs.rmSync(this.compactMcpToolSchemas.root, { recursive: true, force: true, maxRetries: 10, retryDelay: 200 });
});

Given('a configured relajo environment for compact MCP tool listing', function () {
  const world = this.compactMcpToolSchemas;
  fs.writeFileSync(path.join(world.home, '.config', 'relajo', 'config.toml'), [
    `db = "${path.join(world.root, 'relajo.db')}"`,
    '[tiers.cheap]',
    'harness = "claude"',
    'model = "stub-claude-model"',
    '',
  ].join('\n'));
});

When('I call tools\\/list on rel mcp', { timeout: 120000 }, function () {
  const world = this.compactMcpToolSchemas;
  const env = { HOME: world.home, PATH: `${world.bin}:/usr/bin:/bin` };
  const input = `${JSON.stringify({ jsonrpc: '2.0', id: 1, method: 'tools/list', params: {} })}\n`;
  const result = spawnSync(world.rel, ['mcp'], { cwd: world.root, env, encoding: 'utf8', input, timeout: 60000 });
  assert.strictEqual(result.status, 0, `rel mcp: ${result.stdout}${result.stderr}`);
  const trimmed = result.stdout.trim();
  world.rawBytes = Buffer.byteLength(trimmed, 'utf8');
  const reply = JSON.parse(trimmed);
  assert.ok(reply.result && Array.isArray(reply.result.tools), result.stdout);
  world.tools = reply.result.tools;
});

Then('the tools\\/list response is at most {int} bytes', function (maxBytes) {
  const world = this.compactMcpToolSchemas;
  assert.ok(world.rawBytes <= maxBytes, `got ${world.rawBytes} bytes, want at most ${maxBytes} bytes`);
});

Then('all 8 MCP tools retain their names and required parameters', function () {
  const world = this.compactMcpToolSchemas;
  assert.strictEqual(world.tools.length, expectedTools.length, `got ${world.tools.length} tools, want ${expectedTools.length}`);
  const byName = new Map(world.tools.map((t) => [t.name, t]));
  for (const exp of expectedTools) {
    const tool = byName.get(exp.name);
    assert.ok(tool, `missing tool ${exp.name}`);
    const gotRequired = (tool.inputSchema && tool.inputSchema.required) || [];
    assert.deepStrictEqual(gotRequired, exp.required, `${exp.name}: got required ${JSON.stringify(gotRequired)}, want ${JSON.stringify(exp.required)}`);
  }
});

Then('every compact MCP tool description has a 1-line usage hint', function () {
  const world = this.compactMcpToolSchemas;
  for (const tool of world.tools) {
    const lines = tool.description.split('\n');
    const hintLine = lines[lines.length - 1];
    assert.ok(hintLine.startsWith('Example: '), `${tool.name}: got final line ${JSON.stringify(hintLine)}, want Example: prefix`);
    assert.ok(hintLine.includes(' Avoid: '), `${tool.name}: got hint line ${JSON.stringify(hintLine)}, want Avoid: segment`);
  }
});
