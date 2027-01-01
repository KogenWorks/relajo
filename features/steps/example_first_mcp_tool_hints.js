const { Given, When, Then, Before, After } = require('@cucumber/cucumber');
const assert = require('assert');
const fs = require('fs');
const os = require('os');
const path = require('path');
const { spawnSync } = require('child_process');

const tags = '@example-first-mcp-tool-hints';

Before({ tags, timeout: 600000 }, function () {
  const root = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), 'rel-mcp-hints-')));
  const world = {
    root,
    home: path.join(root, 'home'),
    bin: path.join(root, 'bin'),
    rel: path.join(root, 'bin', 'rel'),
    tools: [],
  };
  this.exampleFirstHints = world;
  fs.mkdirSync(path.join(world.home, '.config', 'relajo'), { recursive: true });
  fs.mkdirSync(world.bin);
  const built = spawnSync('go', ['build', '-o', world.rel, './cmd/rel'], { encoding: 'utf8' });
  assert.strictEqual(built.status, 0, built.stderr);
});

After({ tags }, function () {
  fs.rmSync(this.exampleFirstHints.root, { recursive: true, force: true, maxRetries: 10, retryDelay: 200 });
});

function extractExampleJSON(exampleText) {
  const start = exampleText.indexOf('{');
  assert.ok(start >= 0, `expected JSON object in example: ${exampleText}`);
  let depth = 0;
  let inString = false;
  let escaped = false;
  for (let i = start; i < exampleText.length; i += 1) {
    const ch = exampleText[i];
    if (inString) {
      if (escaped) {
        escaped = false;
      } else if (ch === '\\') {
        escaped = true;
      } else if (ch === '"') {
        inString = false;
      }
      continue;
    }
    if (ch === '"') {
      inString = true;
    } else if (ch === '{') {
      depth += 1;
    } else if (ch === '}') {
      depth -= 1;
      if (depth === 0) {
        return JSON.parse(exampleText.slice(start, i + 1));
      }
    }
  }
  assert.fail(`unterminated JSON object in example: ${exampleText}`);
}

Given('a configured relajo environment for MCP tool listing', function () {
  const world = this.exampleFirstHints;
  fs.writeFileSync(path.join(world.home, '.config', 'relajo', 'config.toml'), [
    `db = "${path.join(world.root, 'relajo.db')}"`,
    '[tiers.cheap]',
    'harness = "claude"',
    'model = "stub-claude-model"',
    '',
  ].join('\n'));
});

When('I request tools\\/list from rel mcp', { timeout: 120000 }, function () {
  const world = this.exampleFirstHints;
  const env = { HOME: world.home, PATH: `${world.bin}:/usr/bin:/bin` };
  const input = `${JSON.stringify({ jsonrpc: '2.0', id: 1, method: 'tools/list', params: {} })}\n`;
  const result = spawnSync(world.rel, ['mcp'], { cwd: world.root, env, encoding: 'utf8', input, timeout: 60000 });
  assert.strictEqual(result.status, 0, `rel mcp: ${result.stdout}${result.stderr}`);
  const reply = JSON.parse(result.stdout.trim());
  assert.ok(reply.result && Array.isArray(reply.result.tools), result.stdout);
  world.tools = reply.result.tools;
});

Then('every MCP tool description ends with a 1-line usage example and error-avoidance hint', function () {
  const world = this.exampleFirstHints;
  assert.ok(world.tools.length > 0, 'expected at least one MCP tool');
  for (const tool of world.tools) {
    const lines = tool.description.split('\n');
    const hintLine = lines[lines.length - 1];
    assert.ok(hintLine.startsWith('Example: '), `${tool.name}: got final line ${JSON.stringify(hintLine)}, want Example: prefix`);
    const avoidIdx = hintLine.indexOf(' Avoid: ');
    assert.ok(avoidIdx > 'Example: '.length, `${tool.name}: got hint line ${JSON.stringify(hintLine)}, want Avoid: segment`);
    const avoidText = hintLine.slice(avoidIdx + ' Avoid: '.length).trim();
    assert.ok(avoidText.length > 0, `${tool.name}: empty Avoid hint`);
  }
});

Then('every usage example contains a valid JSON object matching its tool input schema', function () {
  const world = this.exampleFirstHints;
  for (const tool of world.tools) {
    const hintLine = tool.description.split('\n').pop();
    const exampleText = hintLine.slice('Example: '.length, hintLine.indexOf(' Avoid: '));
    const sample = extractExampleJSON(exampleText);
    const props = tool.inputSchema.properties || {};
    const required = tool.inputSchema.required || [];
    for (const key of Object.keys(sample)) {
      assert.ok(key in props, `${tool.name}: example key ${key} not in inputSchema.properties`);
    }
    for (const reqKey of required) {
      assert.ok(reqKey in sample, `${tool.name}: required key ${reqKey} missing from example`);
    }
  }
});
