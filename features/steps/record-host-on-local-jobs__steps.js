const { Given, When, Then, Before, After } = require('@cucumber/cucumber');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const { spawnSync } = require('node:child_process');

const tags = '@record-host-on-local-jobs';

Before({ tags }, function () {
  const root = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), 'rel-host-')));
  const world = { root, home: path.join(root, 'home'), bin: path.join(root, 'bin'), work: path.join(root, 'work') };
  for (const directory of [world.home, world.bin, world.work]) fs.mkdirSync(directory);
  world.rel = path.join(world.bin, 'rel');
  world.env = { PATH: `${world.bin}${path.delimiter}${process.env.PATH}`, HOME: world.home };
  this.hostRecording = world;
});

After({ tags }, function () {
  fs.rmSync(this.hostRecording.root, { recursive: true, force: true, maxRetries: 10, retryDelay: 200 });
});

function rel(world, args) {
  const result = spawnSync(world.rel, args, { cwd: world.work, env: world.env, encoding: 'utf8', timeout: 90000 });
  assert.strictEqual(result.status, 0, `rel ${args.join(' ')}: ${result.stdout}${result.stderr}`);
  return result.stdout;
}

function startedJob(text) {
  const job = text.match(/job-[A-Za-z0-9_-]+/);
  assert.ok(job, `got ${JSON.stringify(text)}, want a job id`);
  return job[0];
}

Given('a host-recording machine', { timeout: 110000 }, function () {
  const world = this.hostRecording;
  const built = spawnSync('go', ['build', '-o', world.rel, './cmd/rel'], { encoding: 'utf8' });
  assert.strictEqual(built.status, 0, built.stderr);
  const ssh = '#!/bin/sh\ncase "$*" in *list*) ;; *) echo job-on-remote-host ;; esac\n';
  fs.writeFileSync(path.join(world.bin, 'ssh'), ssh, { mode: 0o755 });
  const config = path.join(world.home, '.config', 'relajo');
  fs.mkdirSync(config, { recursive: true });
  fs.writeFileSync(path.join(config, 'config.toml'), [
    `db = "${path.join(world.root, 'relajo.db')}"`,
    '[tiers.cheap]',
    'harness = "claude"',
    'model = "stub-model"',
    '[hosts.faraway-host]',
    'ssh = "faraway-destination"',
    '',
  ].join('\n'));
});

When('a local job is started', function () {
  const world = this.hostRecording;
  world.job = startedJob(rel(world, ['job', 'add', '--capability', 'claude', '--', 'true']));
});

When('a job is started on the remote host {string}', function (host) {
  const world = this.hostRecording;
  world.job = startedJob(rel(world, ['sessions', 'start', 'claude', '--background', '--host', host, '--model', 'stub-model', '--', 'say done']));
});

function assertListedHost(world, host) {
  const listed = rel(world, ['job', 'list']);
  const row = listed.split('\n').find((line) => line.includes(world.job));
  assert.ok(row, `got ${JSON.stringify(listed)}, want a row for ${world.job}`);
  assert.ok(row.split(/\s+/).includes(`host=${host}`), `got row ${JSON.stringify(row)}, want host=${host}`);
  const entry = JSON.parse(rel(world, ['job', 'list', '--json'])).find((job) => job.id === world.job);
  assert.ok(entry, `job ${world.job} is not listed`);
  assert.strictEqual(entry.host, host);
}

Then("the job list shows this machine's name as the job's host", function () {
  assertListedHost(this.hostRecording, os.hostname());
});

Then('the job list shows {string} as the job\'s host', function (host) {
  assertListedHost(this.hostRecording, host);
});
