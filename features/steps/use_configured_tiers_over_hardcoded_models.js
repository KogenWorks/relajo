const { Given, When, Then, Before, After } = require('@cucumber/cucumber');
const assert = require('assert');
const fs = require('fs');
const os = require('os');
const path = require('path');
const { spawn, spawnSync } = require('child_process');

const tags = '@configured-tiers';

function fakeClaude(logFile) {
  const fs = require('fs');
  const args = process.argv.slice(2);
  const model = args.includes('--model') ? args[args.indexOf('--model') + 1] : undefined;
  fs.appendFileSync(logFile, JSON.stringify({ model, home: process.env.CLAUDE_CONFIG_DIR }) + '\n');
  if (process.env.FAKE_EXHAUSTED) {
    const resetsAt = Math.floor(Date.now() / 1000) + 3600;
    process.stdout.write(JSON.stringify({ type: 'rate_limit_event', unifiedWindows: { five_hour: { utilization: 1, resetsAt } } }) + '\n');
  }
}

Before({ tags, timeout: 600000 }, function () {
  const root = fs.mkdtempSync(path.join(os.tmpdir(), 'rel-tiers-'));
  const world = {
    root,
    home: path.join(root, 'home'),
    bin: path.join(root, 'bin'),
    work: path.join(root, 'work'),
    db: path.join(root, 'relajo.db'),
    log: path.join(root, 'calls.jsonl'),
    rel: path.join(root, 'rel'),
  };
  this.configuredTiers = world;
  for (const dir of [path.join(world.home, '.config', 'relajo'), world.bin, world.work]) fs.mkdirSync(dir, { recursive: true });
  const built = spawnSync('go', ['build', '-o', world.rel, './cmd/rel'], { encoding: 'utf8' });
  assert.strictEqual(built.status, 0, built.stderr);
  fs.writeFileSync(path.join(world.bin, 'claude'), `#!${process.execPath}\n(${fakeClaude.toString()})(${JSON.stringify(world.log)});\n`, { mode: 0o755 });
});

After({ tags }, function () {
  fs.rmSync(this.configuredTiers.root, { recursive: true, force: true, maxRetries: 10, retryDelay: 100 });
});

function environment(world, extraEnv) {
  const env = Object.fromEntries(Object.entries(process.env).filter(([key]) => !key.startsWith('RELAJO_') && key !== 'CLAUDE_CONFIG_DIR'));
  return Object.assign(env, { HOME: world.home, PATH: world.bin + path.delimiter + process.env.PATH }, extraEnv);
}

function rel(world, args, extraEnv = {}, input = '') {
  return spawnSync(world.rel, ['--db', world.db, ...args], { cwd: world.work, env: environment(world, extraEnv), encoding: 'utf8', input, timeout: 60000 });
}

async function serveUntilCalled(world) {
  const server = spawn(world.rel, ['--db', world.db, 'serve', '--poll', '50ms'], { cwd: world.work, env: environment(world), stdio: 'ignore' });
  const exited = new Promise((resolve) => server.on('exit', resolve));
  for (let attempt = 0; attempt < 600 && !fs.existsSync(world.log); attempt++) await new Promise((resolve) => setTimeout(resolve, 50));
  server.kill('SIGINT');
  await exited;
}

function relOk(world, args, extraEnv, input) {
  const result = rel(world, args, extraEnv, input);
  assert.strictEqual(result.status, 0, `rel ${args.join(' ')}: ${result.stdout}${result.stderr}`);
  return result.stdout.trim();
}

function configure(world, text) {
  fs.writeFileSync(path.join(world.home, '.config', 'relajo', 'config.toml'), text);
}

function calls(world) {
  if (!fs.existsSync(world.log)) return [];
  return fs.readFileSync(world.log, 'utf8').trim().split('\n').map((line) => JSON.parse(line));
}

Given('two claude accounts and a cheap claude tier with model {string}', function (model) {
  const world = this.configuredTiers;
  world.secondHome = path.join(world.root, 'second');
  configure(world, [
    'prefer = ["first", "second"]',
    '[accounts.first]',
    'harness = "claude"',
    `home = "${path.join(world.root, 'first')}"`,
    '[accounts.second]',
    'harness = "claude"',
    `home = "${world.secondHome}"`,
    '[tiers.cheap]',
    'harness = "claude"',
    `model = "${model}"`,
    '',
  ].join('\n'));
});

Given('the preferred claude account has no usage left', function () {
  const world = this.configuredTiers;
  relOk(world, ['sessions', 'start', 'claude', '--model', 'named', '--', 'use it up'], { RELAJO_ACCOUNT: 'first', FAKE_EXHAUSTED: '1' });
  fs.rmSync(world.log);
});

Given('no tiers are configured', function () {
  configure(this.configuredTiers, '');
});

Given('a job done by a codex worker', function () {
  const world = this.configuredTiers;
  relOk(world, ['capability', 'add', 'build', '--max', '1']);
  const jobId = relOk(world, ['job', 'add', '--capability', 'build', '--cwd', world.work, '--', 'echo', 'ok']);
  world.jobId = jobId;
  const transcript = path.join(world.root, 'worker.jsonl');
  fs.writeFileSync(transcript, JSON.stringify({ type: 'user', timestamp: new Date().toISOString(), message: { content: 'fix' } }) + '\n');
  relOk(world, ['sessions', 'add', transcript, '--harness', 'codex', '--id', 'worker-session', '--job', jobId]);
  relOk(world, ['commitment', 'add', jobId, 'the handler returns 200']);
  const artifact = path.join(world.work, 'change.diff');
  fs.writeFileSync(artifact, '+ return 200\n');
  relOk(world, ['job', 'artifact', jobId, artifact]);
});

When('I start a claude session without naming a model', function () {
  this.configuredTiers.result = rel(this.configuredTiers, ['sessions', 'start', 'claude', '--', 'do the task']);
});

When('I review the job with claude without naming a model', function () {
  const world = this.configuredTiers;
  world.result = rel(world, ['review', '--job', world.jobId, '--harness', 'claude']);
});

Then('claude ran model {string} on the second account', function (model) {
  const world = this.configuredTiers;
  assert.strictEqual(world.result.status, 0, world.result.stdout + world.result.stderr);
  const got = calls(world);
  const want = [{ model, home: world.secondHome }];
  assert.deepStrictEqual(got, want, `got ${JSON.stringify(got)}, want ${JSON.stringify(want)}`);
});

Then('it fails saying no model is configured and no harness runs', function () {
  const world = this.configuredTiers;
  const { status, stdout, stderr } = world.result;
  assert.notStrictEqual(status, 0, `got status 0, want failure: ${stdout}${stderr}`);
  assert.match(stdout + stderr, /no model configured/);
  assert.deepStrictEqual(calls(world), [], `got calls ${JSON.stringify(calls(world))}, want none`);
});

Given('a custom tier {string} with model {string}', function (tier, model) {
  const world = this.configuredTiers;
  configure(world, `[tiers.${tier}]\nharness = "claude"\nmodel = "${model}"\ncapability = "build"\n`);
  relOk(world, ['capability', 'add', 'build', '--max', '1']);
});

When('I call the spawn tool with tier {string}', function (tier) {
  const world = this.configuredTiers;
  const request = { jsonrpc: '2.0', id: 1, method: 'tools/call', params: { name: 'relajo_spawn', arguments: { task: 'do the task', tier } } };
  world.reply = JSON.parse(relOk(world, ['mcp'], {}, JSON.stringify(request) + '\n')).result;
});

function queuedJobs(world) {
  return relOk(world, ['job', 'list']);
}

Then('a job is queued that starts claude with model {string}', { timeout: 60000 }, async function (model) {
  const world = this.configuredTiers;
  assert.strictEqual(world.reply.isError, false, `got reply ${JSON.stringify(world.reply)}, want success`);
  const jobId = world.reply.content[0].text.split('\n')[0];
  assert.ok(queuedJobs(world).includes(jobId), `got jobs ${queuedJobs(world)}, want ${jobId}`);
  await serveUntilCalled(world);
  const got = calls(world).map((call) => call.model);
  assert.deepStrictEqual(got, [model], `got models ${JSON.stringify(got)}, want ${model}`);
});

Then('the spawn tool refuses the unknown tier {string} and queues no job', function (tier) {
  const world = this.configuredTiers;
  const text = world.reply.content[0].text;
  assert.strictEqual(world.reply.isError, true, `got reply ${text}, want an error`);
  assert.ok(text.includes(`unknown tier "${tier}"`), `got ${text}, want an unknown tier error naming ${tier}`);
  assert.ok(!queuedJobs(world).includes('job-'), `got jobs ${queuedJobs(world)}, want none`);
});
