const { Given, When, Then, Before, After } = require('@cucumber/cucumber');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const { spawnSync } = require('node:child_process');

const tags = '@record-parent-session-on-jobs';
const sessionVariables = {
  'Claude Code': 'CLAUDE_CODE_SESSION_ID',
  Codex: 'CODEX_THREAD_ID',
  Antigravity: 'ANTIGRAVITY_CONVERSATION_ID',
};

Before({ tags }, function () {
  const root = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), 'rel-parent-')));
  const world = { root, home: path.join(root, 'home'), bin: path.join(root, 'bin'), work: path.join(root, 'work') };
  for (const directory of [world.home, world.bin, world.work]) fs.mkdirSync(directory);
  world.rel = path.join(world.bin, 'rel');
  world.env = { PATH: `${world.bin}${path.delimiter}${process.env.PATH}`, HOME: world.home };
  this.parentRecording = world;
});

After({ tags, timeout: 100000 }, function () {
  const world = this.parentRecording;
  if (world.executing) rel(world, ['job', 'wait', world.job, '--timeout', '60s']);
  fs.rmSync(world.root, { recursive: true, force: true, maxRetries: 10, retryDelay: 200 });
});

function rel(world, args, { env = {}, input } = {}) {
  const result = spawnSync(world.rel, args, { cwd: world.work, env: { ...world.env, ...env }, input, encoding: 'utf8', timeout: 90000 });
  assert.strictEqual(result.status, 0, `rel ${args.join(' ')}: ${result.stdout}${result.stderr}`);
  return result.stdout;
}

function startedJob(text) {
  const job = text.match(/job-[A-Za-z0-9_-]+/);
  assert.ok(job, `got ${JSON.stringify(text)}, want a job id`);
  return job[0];
}

Given('a parent-recording machine', { timeout: 110000 }, function () {
  const world = this.parentRecording;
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
});

When('the {} session {string} starts a job with {string} and no parent option', { timeout: 100000 }, function (harness, session, command) {
  const world = this.parentRecording;
  const env = { [sessionVariables[harness]]: session };
  const commands = {
    'job add': ['job', 'add', '--capability', 'claude', '--', 'true'],
    'sessions start --background': ['sessions', 'start', 'claude', '--background', '--model', 'stub-model', '--', 'say done'],
  };
  world.job = startedJob(rel(world, commands[command], { env }));
  world.executing = command !== 'job add';
});

When('the Antigravity session {string} starts a job through the MCP spawn tool', { timeout: 100000 }, function (session) {
  const world = this.parentRecording;
  const params = {
    name: 'relajo_spawn',
    arguments: { task: 'say done', cwd: world.work },
    _meta: { 'antigravity.google/conversation_id': session, 'antigravity.google/root_conversation_id': `root-of-${session}` },
  };
  const output = rel(world, ['mcp'], { input: `${JSON.stringify({ jsonrpc: '2.0', id: 1, method: 'tools/call', params })}\n` });
  const { result } = JSON.parse(output.trim());
  assert.ok(result && !result.isError, `relajo_spawn: ${output}`);
  world.job = startedJob(result.content[0].text);
  world.executing = true;
});

Then('the started job shows parent {string}', function (session) {
  const world = this.parentRecording;
  const jobs = JSON.parse(rel(world, ['job', 'list', '--json', '--full']));
  const job = jobs.find((entry) => entry.id === world.job);
  assert.ok(job, `job ${world.job} is not listed`);
  assert.strictEqual(job.parent || '', session);
});
