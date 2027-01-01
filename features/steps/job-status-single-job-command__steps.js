const { Given, When, Then, After } = require('@cucumber/cucumber');
const assert = require('node:assert/strict');
const { spawn, spawnSync } = require('node:child_process');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const { setTimeout: sleep } = require('node:timers/promises');

const P = 'job-status-single-job-command:';

function rel(world, args) {
  return spawnSync(world.bin, ['--db', world.db, ...args], { cwd: world.root, env: world.env, encoding: 'utf8', timeout: 60000 });
}

function succeed(world, args) {
  const result = rel(world, args);
  assert.equal(result.status, 0, `rel ${args.join(' ')}: ${result.error ?? ''}${result.stdout}${result.stderr}`);
  return result.stdout;
}

function addJob(world, command) {
  return succeed(world, ['job', 'add', '--capability', 'claude', '--cwd', world.root, '--', ...command]).trim();
}

After({ timeout: 70000 }, async function () {
  const world = this.singleJobStatus;
  if (!world) return;
  if (world.runner) {
    succeed(world, ['job', 'stop', world.id]);
    await world.runnerExit;
  }
  fs.rmSync(world.root, { recursive: true, force: true });
});

Given(`${P} a job store`, { timeout: 115000 }, function () {
  const root = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), 'rel-one-')));
  const world = {
    root,
    bin: path.join(root, 'rel'),
    db: path.join(root, 'relajo.db'),
    env: { HOME: root, PATH: `${root}:/usr/bin:/bin` },
  };
  this.singleJobStatus = world;
  const configDir = path.join(root, '.config', 'relajo');
  fs.mkdirSync(configDir, { recursive: true });
  fs.writeFileSync(path.join(configDir, 'config.toml'), '[hosts.worker]\nssh = "bot@worker.local"\ncapabilities = ["browser"]\n');
  const built = spawnSync('go', ['build', '-o', world.bin, './cmd/rel'], { encoding: 'utf8', timeout: 100000 });
  assert.equal(built.status, 0, `${built.error ?? ''}${built.stderr}`);
  succeed(world, ['capability', 'add', 'claude', '--max', '4']);
});

Given(`${P} a job that has finished printing {string}`, { timeout: 70000 }, function (text) {
  const world = this.singleJobStatus;
  world.id = addJob(world, ['echo', text]);
  succeed(world, ['job', 'run', world.id]);
});

Given(`${P} a job that is still running`, { timeout: 70000 }, async function () {
  const world = this.singleJobStatus;
  world.id = addJob(world, ['sleep', '60']);
  world.runner = spawn(world.bin, ['--db', world.db, 'job', 'run', world.id], { cwd: world.root, env: world.env, stdio: 'ignore' });
  world.runnerExit = new Promise((resolve) => world.runner.once('exit', resolve));
  while (!succeed(world, ['job', 'list']).includes('status=running')) await sleep(50);
});

Given(`${P} a job stored as running on a remote host that reports it failed`, { timeout: 70000 }, function () {
  const world = this.singleJobStatus;
  world.id = 'job-remote-1';
  const reply = path.join(world.root, 'reply.jsonl');
  const write = (message) => fs.writeFileSync(reply, `${JSON.stringify({ path: world.id, line: 0, column: 0, level: 'note', message })}\n`);
  fs.writeFileSync(path.join(world.root, 'ssh'), `#!/bin/sh\ncase "$*" in\n*add*) echo ${world.id} ;;\n*) exec cat '${reply}' ;;\nesac\n`, { mode: 0o755 });
  write('status=running capability=browser');
  const id = succeed(world, ['job', 'add', '--capability', 'browser', '--cwd', world.root, '--', 'true']).trim();
  assert.equal(id, world.id);
  write('status=failed capability=browser exit_code=3 result="remote-answer"');
});

When(`${P} I ask for the status of that job`, { timeout: 70000 }, function () {
  const world = this.singleJobStatus;
  world.result = rel(world, ['job', 'status', world.id]);
});

When(`${P} I ask for the status of job {string}`, { timeout: 70000 }, function (id) {
  const world = this.singleJobStatus;
  world.result = rel(world, ['job', 'status', id]);
});

Then(`${P} the command succeeds without help text`, function () {
  const { status, stdout, stderr } = this.singleJobStatus.result;
  assert.equal(status, 0, `got exit ${status}, want 0: ${stdout}${stderr}`);
  assert.ok(!stdout.includes('Usage:'), `got help text: ${stdout}`);
});

Then(`${P} the output shows that job with {string}`, function (details) {
  const { id, result } = this.singleJobStatus;
  assert.ok(result.stdout.startsWith(`${id}:`), `got ${result.stdout}, want it to start with ${id}`);
  for (const detail of details.split(', ')) {
    assert.ok(result.stdout.includes(detail), `got ${result.stdout}, want ${detail}`);
  }
});

Then(`${P} the command fails saying {string} was not found`, function (id) {
  const { status, stdout, stderr } = this.singleJobStatus.result;
  const output = `${stdout}${stderr}`;
  assert.ok(status > 0, `got exit ${status}, want non-zero: ${output}`);
  assert.ok(output.includes(id) && output.includes('not found'), `got ${output}, want ${id} not found`);
  assert.ok(!output.includes('Usage:'), `got help text: ${output}`);
});
