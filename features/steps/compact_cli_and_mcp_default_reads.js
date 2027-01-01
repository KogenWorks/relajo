const { Given, When, Then, After } = require('@cucumber/cucumber');
const assert = require('node:assert/strict');
const { spawnSync } = require('node:child_process');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const { DatabaseSync } = require('node:sqlite');

const P = 'compact-cli-and-mcp-default-reads:';

function run(world, args, input) {
  const result = spawnSync(world.bin, args, { cwd: world.root, env: world.env, input, encoding: 'utf8', timeout: 60000 });
  assert.equal(result.status, 0, `rel ${args.join(' ')}: ${result.error ?? ''}${result.stdout}${result.stderr}`);
  return result.stdout;
}

function mcp(world, method, params) {
  const line = run(world, ['mcp'], `${JSON.stringify({ jsonrpc: '2.0', id: 1, method, params })}\n`).trim();
  const reply = JSON.parse(line);
  assert.ok(reply.result, line);
  return { line, result: reply.result };
}

After({ tags: '@compact-cli-and-mcp-default-reads' }, function () {
  if (this.compactReads) fs.rmSync(this.compactReads.root, { recursive: true, force: true });
});

Given(`${P} a store with three tiers, {int} jobs and {int} sessions with long text under the home directory`, { timeout: 600000 }, function (jobs, sessions) {
  const root = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), 'rel-compact-')));
  const home = path.join(root, 'home');
  const db = path.join(root, 'relajo.db');
  const bin = path.join(root, 'rel');
  const world = { root, home, bin, env: { HOME: home, PATH: '/usr/bin:/bin' } };
  this.compactReads = world;
  fs.mkdirSync(path.join(home, '.config', 'relajo'), { recursive: true });
  let config = `db = "${db}"\n`;
  for (const tier of ['cheap', 'standard', 'deep']) {
    config += `[tiers.${tier}]\nharness = "claude"\nmodel = "stub-model"\ndescription = "${'d'.repeat(300)}"\n`;
  }
  fs.writeFileSync(path.join(home, '.config', 'relajo', 'config.toml'), config);
  const built = spawnSync('go', ['build', '-o', bin, './cmd/rel'], { encoding: 'utf8' });
  assert.equal(built.status, 0, built.stderr);
  run(world, ['capability', 'add', 'claude', '--max', '4']);

  const database = new DatabaseSync(db);
  try {
    database.exec('PRAGMA busy_timeout = 10000');
    database.exec('BEGIN');
    const now = Math.floor(Date.now() / 1000);
    const cwd = path.join(home, 'work', 'project');
    const job = database.prepare(`INSERT INTO jobs (id, capability, command_json, cwd, status, tier, result, created_at, updated_at)
      VALUES (?, 'claude', '["true"]', ?, 'running', 'cheap', ?, ?, ?)`);
    for (let i = 0; i < jobs; i++) job.run(`compact-job-${i}`, cwd, 'result '.repeat(200), now - i, now - i);
    const session = database.prepare(`INSERT INTO sessions (id, harness, state, cwd, summary, first_prompt, started_at, last_entry_at, last_activity_at, created_at, updated_at)
      VALUES (?, 'claude', 'idle', ?, ?, ?, ?, ?, ?, ?, ?)`);
    const index = database.prepare('INSERT INTO sessions_fts (id, summary, first_prompt) VALUES (?, ?, ?)');
    const text = `needle ${'long text '.repeat(200)}`;
    for (let i = 0; i < sessions; i++) {
      const at = now - 86400 * 3 - i;
      session.run(`compact-sess-${i}`, cwd, text, text, at, at, at, at, at);
      index.run(`compact-sess-${i}`, text, text);
    }
    database.exec('COMMIT');
  } finally {
    database.close();
  }
});

When(`${P} I make every default CLI read and MCP read`, { timeout: 120000 }, function () {
  const world = this.compactReads;
  const cli = [
    ['fleet'], ['--jsonl', 'fleet'], ['fleet', '--json'],
    ['job', 'list'], ['--jsonl', 'job', 'list'], ['job', 'list', '--json'],
    ['sessions', 'list'], ['--jsonl', 'sessions', 'list'], ['sessions', 'list', '--json'],
    ['sessions', 'find', 'needle'], ['--jsonl', 'sessions', 'find', 'needle'],
  ];
  world.reads = cli.map((args) => ({ name: `rel ${args.join(' ')}`, text: run(world, args) }));
  for (const [tool, args] of [
    ['relajo_fleet', {}], ['relajo_status', {}], ['relajo_sessions', {}], ['relajo_sessions', { query: 'needle' }],
  ]) {
    const { result } = mcp(world, 'tools/call', { name: tool, arguments: args });
    assert.equal(result.isError, false, result.content[0].text);
    world.reads.push({ name: `${tool} ${JSON.stringify(args)}`, text: result.content.map((part) => part.text).join('') });
  }
});

Then(`${P} each read is at most {int} bytes`, function (limit) {
  const over = this.compactReads.reads
    .map((read) => ({ name: read.name, bytes: Buffer.byteLength(read.text, 'utf8') }))
    .filter((read) => read.bytes > limit);
  assert.deepEqual(over, [], `reads over ${limit} bytes`);
});

Then(`${P} each read still shows records`, function () {
  for (const read of this.compactReads.reads) {
    assert.match(read.text, /compact-(job|sess)-\d+/, `${read.name}: ${read.text}`);
  }
});

Then(`${P} list reads shorten the home directory and omit default values`, function () {
  const { reads, home } = this.compactReads;
  for (const read of reads) {
    assert.ok(!read.text.includes(home), `${read.name} shows the full home path: ${read.text}`);
    assert.ok(!/namespace=default|"namespace":"default"|check=unchecked|"check":"unchecked"/.test(read.text), `${read.name}: ${read.text}`);
  }
  for (const name of ['rel job list', 'rel sessions list', 'relajo_sessions {}']) {
    const read = reads.find((candidate) => candidate.name === name);
    assert.ok(read.text.includes('cwd=~/work/project'), `${name}: ${read.text}`);
  }
});

When(`${P} an MCP client initializes and lists the tools`, function () {
  const world = this.compactReads;
  world.initialized = mcp(world, 'initialize', {});
  world.listed = mcp(world, 'tools/list', {});
});

Then(`${P} the tools\\/list response is at most {int} bytes and names all {int} tools`, function (limit, count) {
  const { line, result } = this.compactReads.listed;
  assert.equal(result.tools.length, count);
  assert.ok(Buffer.byteLength(line, 'utf8') <= limit, `tools/list: got ${Buffer.byteLength(line, 'utf8')} bytes, want at most ${limit}`);
});

Then(`${P} the initialize instructions are at most {int} bytes`, function (limit) {
  const size = Buffer.byteLength(this.compactReads.initialized.result.instructions, 'utf8');
  assert.ok(size > 0 && size <= limit, `instructions: got ${size} bytes, want 1 to ${limit}`);
});
