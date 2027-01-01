const { Given, When, Then, Before, After } = require('@cucumber/cucumber');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const readline = require('node:readline');
const { spawn, spawnSync } = require('node:child_process');

const tags = '@auto-detect-mcp-caller-session';
const prefix = 'auto-detect-mcp-caller-session:';

Before({ tags }, function () {
  const root = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), 'rel-caller-')));
  const world = { root, home: path.join(root, 'home'), bin: path.join(root, 'bin'), work: path.join(root, 'work'), jobs: [], servers: [] };
  for (const directory of [world.home, world.bin, world.work]) fs.mkdirSync(directory);
  world.rel = path.join(world.bin, 'rel');
  world.env = { PATH: `${world.bin}${path.delimiter}${process.env.PATH}`, HOME: world.home };
  this.caller = world;
});

After({ tags, timeout: 100000 }, async function () {
  const world = this.caller;
  await Promise.all(world.servers.map((server) => server.close()));
  if (world.jobs.length > 0) rel(world, ['job', 'wait', ...world.jobs, '--timeout', '60s']);
  fs.rmSync(world.root, { recursive: true, force: true, maxRetries: 10, retryDelay: 200 });
});

function rel(world, args) {
  const result = spawnSync(world.rel, args, { cwd: world.work, env: world.env, encoding: 'utf8', timeout: 90000 });
  assert.strictEqual(result.status, 0, `rel ${args.join(' ')}: ${result.stdout}${result.stderr}`);
  return result.stdout;
}

Given(`${prefix} a machine with the receiver session {string}`, { timeout: 110000 }, function (receiver) {
  const world = this.caller;
  const built = spawnSync('go', ['build', '-o', world.rel, './cmd/rel'], { encoding: 'utf8' });
  assert.strictEqual(built.status, 0, built.stderr);
  fs.writeFileSync(path.join(world.bin, 'claude'), '#!/bin/sh\necho \'{"type":"result","result":"done"}\'\n', { mode: 0o755 });
  const config = path.join(world.home, '.config', 'relajo');
  fs.mkdirSync(config, { recursive: true });
  fs.writeFileSync(path.join(config, 'config.toml'), [
    `db = "${path.join(world.root, 'relajo.db')}"`,
    '[tiers.cheap]',
    'harness = "claude"',
    'model = "stub-model"',
    '',
  ].join('\n'));
  const transcript = path.join(world.root, 'receiver.jsonl');
  fs.writeFileSync(transcript, '{"type":"user","message":{"role":"user","content":"hello"}}\n');
  rel(world, ['sessions', 'add', transcript, '--harness', 'claude', '--id', receiver]);
});

function startServer(world, env) {
  const child = spawn(world.rel, ['mcp'], { cwd: world.work, env, stdio: ['pipe', 'pipe', 'pipe'] });
  let stderr = '';
  child.stderr.on('data', (chunk) => { stderr += chunk; });
  const exited = new Promise((resolve) => child.on('close', resolve));
  const replies = readline.createInterface({ input: child.stdout })[Symbol.asyncIterator]();
  let id = 0;
  const server = {
    async reply(name, args, meta) {
      id += 1;
      const params = { name, arguments: args };
      if (meta) params._meta = meta;
      child.stdin.write(`${JSON.stringify({ jsonrpc: '2.0', id, method: 'tools/call', params })}\n`);
      const { value, done } = await replies.next();
      assert.ok(!done, `rel mcp closed while calling ${name}: ${stderr}`);
      const reply = JSON.parse(value);
      assert.ok(reply.result, `${name}: ${value}`);
      return { isError: Boolean(reply.result.isError), text: reply.result.content[0].text };
    },
    async call(name, args, meta) {
      const result = await server.reply(name, args, meta);
      assert.ok(!result.isError, `${name}: ${result.text}`);
      return result.text;
    },
    async close() {
      child.stdin.end();
      await exited;
    },
  };
  world.servers.push(server);
  return server;
}

const callMetadata = {
  codex: (id) => ({ threadId: id, sessionId: `root-of-${id}` }),
  'agy subagent': (id) => ({ 'antigravity.google/conversation_id': id, 'antigravity.google/root_conversation_id': `root-of-${id}` }),
};

function writeClaudeRecord(directory, sessionId) {
  const sessions = path.join(directory, 'sessions');
  fs.mkdirSync(sessions, { recursive: true });
  fs.writeFileSync(path.join(sessions, `${process.pid}.json`), JSON.stringify({ pid: process.pid, sessionId }));
}

async function spawnWorker(world, server, meta) {
  const text = await server.call('relajo_spawn', { task: 'say done', cwd: world.work }, meta);
  const job = text.match(/job-[A-Za-z0-9_-]+/);
  assert.ok(job, `got spawn result ${JSON.stringify(text)}, want a job id`);
  world.jobs.push(job[0]);
  return job[0];
}

function messageSender(world, receiver, body) {
  const listed = rel(world, ['message', 'list', '--session', receiver]);
  const lines = listed.split('\n').filter((line) => line.includes(`text=${JSON.stringify(body)}`));
  assert.strictEqual(lines.length, 1, `got message list ${JSON.stringify(listed)}, want one message ${JSON.stringify(body)}`);
  const sender = lines[0].match(/sender=(\S+)/)[1];
  return sender === '-' ? '' : sender;
}

function jobParent(world, job) {
  const jobs = JSON.parse(rel(world, ['job', 'list', '--json', '--full']));
  const found = jobs.find((entry) => entry.id === job);
  assert.ok(found, `job ${job} is not listed`);
  return found.parent || '';
}

When(`${prefix} these MCP clients each send a message to {string} and spawn a worker`, { timeout: 100000 }, async function (receiver, table) {
  const world = this.caller;
  world.observed = [];
  const parentJobs = {};
  for (const row of table.hashes()) {
    const env = { ...world.env };
    for (const name of ['RELAJO_SESSION', 'CLAUDE_CODE_SESSION_ID']) {
      if (row[name]) env[name] = row[name];
    }
    const parent = row['worker job of'];
    if (parent) {
      if (!parentJobs[parent]) {
        const starter = startServer(world, { ...world.env, RELAJO_SESSION: parent });
        parentJobs[parent] = await spawnWorker(world, starter);
      }
      env.RELAJO_JOB = parentJobs[parent];
    }
    let claudeDir = path.join(world.home, '.claude');
    if (row['claude config dir'] === 'custom') {
      claudeDir = path.join(world.root, 'claude-config');
      env.CLAUDE_CONFIG_DIR = claudeDir;
    }
    if (row['claude record']) writeClaudeRecord(claudeDir, row['claude record']);
    const harness = row['calling harness'];
    const meta = harness ? callMetadata[harness](row['its conversation']) : undefined;
    const server = startServer(world, env);
    await server.call('relajo_message', { session: receiver, message: `from ${row.client}` }, meta);
    const job = await spawnWorker(world, server, meta);
    world.observed.push({ client: row.client, sender: messageSender(world, receiver, `from ${row.client}`), parent: jobParent(world, job) });
    fs.rmSync(claudeDir, { recursive: true, force: true });
  }
});

Then(`${prefix} the message sender and the worker parent of each client are`, function (table) {
  const want = table.hashes().map((row) => ({ client: row.client, sender: row.session, parent: row.session }));
  assert.deepStrictEqual(this.caller.observed, want);
});

When(`${prefix} a Claude Code MCP server started in {string} sends {string} to {string}`, async function (conversation, body, receiver) {
  const world = this.caller;
  writeClaudeRecord(path.join(world.home, '.claude'), conversation);
  world.claude = startServer(world, { ...world.env, CLAUDE_CODE_SESSION_ID: conversation });
  await world.claude.call('relajo_message', { session: receiver, message: body });
  world.receiver = receiver;
});

When(`${prefix} the Claude Code conversation is replaced by {string} and the same server sends {string} to {string}`, async function (conversation, body, receiver) {
  const world = this.caller;
  writeClaudeRecord(path.join(world.home, '.claude'), conversation);
  await world.claude.call('relajo_message', { session: receiver, message: body });
});

When(`${prefix} one Codex MCP server sends {string} from thread {string} and {string} from thread {string} to {string}`, async function (first, firstThread, second, secondThread, receiver) {
  const world = this.caller;
  const codex = startServer(world, world.env);
  await codex.call('relajo_message', { session: receiver, message: first }, callMetadata.codex(firstThread));
  await codex.call('relajo_message', { session: receiver, message: second }, callMetadata.codex(secondThread));
});

Then(`${prefix} the message {string} is from {string}`, function (body, sender) {
  assert.strictEqual(messageSender(this.caller, this.caller.receiver, body), sender);
});

When(`${prefix} these MCP clients each send a message to {string} asking to be notified`, { timeout: 100000 }, async function (receiver, table) {
  const world = this.caller;
  world.asked = [];
  for (const row of table.hashes()) {
    const env = { ...world.env };
    if (row.RELAJO_SESSION) env.RELAJO_SESSION = row.RELAJO_SESSION;
    const server = startServer(world, env);
    const args = { session: receiver, message: `notify ${row.client}`, 'notify-me': true };
    const result = await server.reply('relajo_message', args, callMetadata.codex(row['codex thread']));
    world.asked.push({ client: row.client, result });
  }
});

Then(`${prefix} the open handoff of each client is from and notifies`, function (table) {
  const world = this.caller;
  const listing = rel(world, ['message', 'handoff', 'list', '--status', 'open']).split('\n');
  const observed = world.asked.map(({ client, result }) => {
    const handoff = /^handoff=(\S+)$/m.exec(result.text);
    assert.ok(!result.isError && handoff, `${client}: got ${JSON.stringify(result)}, want a handoff= line`);
    const line = listing.find((entry) => entry.includes(handoff[1]));
    assert.ok(line, `${client}: got ${JSON.stringify(listing)}, want ${handoff[1]}`);
    return { client, from: /from=(\S+)/.exec(line)[1], notify: /notify=(\S+)/.exec(line)[1] };
  });
  const want = table.hashes().map((row) => ({ client: row.client, from: row.session, notify: row.session }));
  assert.deepStrictEqual(observed, want);
});
