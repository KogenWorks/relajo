const { When, Then, After } = require('@cucumber/cucumber');
const assert = require('node:assert/strict');
const { spawn } = require('node:child_process');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');

const P = 'tighten-context-budget-tests:';

const growths = {
  'default list and status reads may reach 1900 bytes': {
    file: 'runner/output.go',
    find: /(DefaultOutputMaxBytes\s*=\s*)1500\b/,
    replace: '$11900',
  },
  'the MCP tools/list response grows by 200 bytes': {
    file: 'runner/mcp_tools.go',
    find: /Avoid: refresh\./,
    replace: `$&${'x'.repeat(200)}`,
  },
  'the MCP instructions grow by 10 bytes': {
    file: 'runner/mcp.go',
    find: /Delegate bounded, self-contained/,
    replace: `$&${'x'.repeat(10)}`,
  },
};

function testWithGrowth(world, label) {
  const growth = growths[label];
  assert.ok(growth, `unknown growth ${label}`);
  const source = path.resolve(growth.file);
  const text = fs.readFileSync(source, 'utf8');
  assert.match(text, growth.find, `${label}: found nothing to grow in ${growth.file}`);
  const directory = fs.mkdtempSync(path.join(world.root, 'growth-'));
  const grown = path.join(directory, path.basename(source));
  fs.writeFileSync(grown, text.replace(growth.find, growth.replace));
  const overlay = path.join(directory, 'overlay.json');
  fs.writeFileSync(overlay, JSON.stringify({ Replace: { [source]: grown } }));
  return new Promise((resolve, reject) => {
    const child = spawn('go', ['test', '-count=1', '-vet=off', '-overlay', overlay, './cmd/rel', './runner'], {
      detached: true,
      env: { ...process.env, PWD: process.cwd() },
    });
    world.children.add(child);
    let output = '';
    child.stdout.on('data', (data) => { output += data; });
    child.stderr.on('data', (data) => { output += data; });
    child.on('error', reject);
    child.on('close', (status) => {
      world.children.delete(child);
      resolve([label, { status, output }]);
    });
  });
}

When(`${P} the Go tests run with each of these growths:`, { timeout: 600000 }, async function (table) {
  this.contextBudget = { root: fs.mkdtempSync(path.join(os.tmpdir(), 'rel-context-budget-')), children: new Set() };
  const runs = table.raw().map(([label]) => testWithGrowth(this.contextBudget, label));
  this.contextBudget.results = Object.fromEntries(await Promise.all(runs));
});

Then(`${P} the tests report a broken budget for:`, function (table) {
  const missed = table.raw().filter(([label, surface]) => {
    const { status, output } = this.contextBudget.results[label];
    return status === 0 || !output.split('\n').some((line) => line.includes(`budget: ${surface} got `));
  });
  const report = missed.map(([label, surface]) => {
    const { status, output } = this.contextBudget.results[label];
    return `${label}: no broken budget reported for ${surface} (exit ${status})\n${output.slice(-1000)}`;
  });
  assert.equal(missed.length, 0, report.join('\n'));
});

After({ tags: '@tighten-context-budget-tests' }, function () {
  if (!this.contextBudget) return;
  for (const child of this.contextBudget.children) process.kill(-child.pid, 'SIGKILL');
  fs.rmSync(this.contextBudget.root, { recursive: true, force: true, maxRetries: 10, retryDelay: 200 });
});
