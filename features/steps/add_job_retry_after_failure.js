const { Given, When, Then, After, BeforeAll, AfterAll } = require('@cucumber/cucumber');
const assert = require('assert');
const fs = require('fs');
const os = require('os');
const path = require('path');
const { spawnSync } = require('child_process');

let buildDir;
let relBinary;

BeforeAll({ timeout: 600000 }, function () {
  buildDir = fs.mkdtempSync(path.join(os.tmpdir(), 'rel-retry-bin-'));
  relBinary = path.join(buildDir, 'rel');
  const built = spawnSync('go', ['build', '-o', relBinary, './cmd/rel'], { encoding: 'utf8' });
  assert.strictEqual(built.status, 0, built.stderr);
});

AfterAll(function () {
  if (buildDir) fs.rmSync(buildDir, { recursive: true, force: true });
});

After(function () {
  if (this.jobRetry) fs.rmSync(this.jobRetry.root, { recursive: true, force: true });
});

function rel(retry, args) {
  const res = spawnSync(relBinary, args, { cwd: retry.root, env: retry.env, encoding: 'utf8', timeout: 30000 });
  assert.strictEqual(res.status, 0, `${args.join(' ')}: ${res.stdout}${res.stderr}`);
  return res.stdout;
}

function listedJob(retry, id) {
  const jobs = JSON.parse(rel(retry, ['job', 'list', '--json']));
  const job = jobs.find((entry) => entry.id === id);
  assert.ok(job, `job ${id} is not listed: ${JSON.stringify(jobs)}`);
  return job;
}

function commandRuns(retry) {
  return fs.readFileSync(path.join(retry.workDir, 'runs.txt'), 'utf8');
}

Given('a job queue holding a failed job with its own working directory, tier and capability', { timeout: 60000 }, function () {
  const root = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), 'rel-retry-')));
  const workDir = path.join(root, 'work');
  fs.mkdirSync(workDir);
  const configPath = path.join(root, 'config.toml');
  fs.writeFileSync(configPath, '');
  const env = { ...process.env, HOME: root, RELAJO_CONFIG: configPath, RELAJO_DB: path.join(root, 'rel.db') };
  delete env.RELAJO_SESSION;
  delete env.CLAUDE_CODE_SESSION_ID;
  const retry = { root, workDir, env };
  this.jobRetry = retry;

  rel(retry, ['capability', 'add', 'builder', '--max', '1']);
  retry.failedId = rel(retry, [
    'job', 'add', '--capability', 'builder', '--tier', 'cheap', '--cwd', workDir,
    '--', 'sh', '-c', 'echo "$1" >> runs.txt; exit 1', 'sh', 'the full prompt',
  ]).trim();
  rel(retry, ['job', 'run', retry.failedId]);
  assert.strictEqual(listedJob(retry, retry.failedId).status, 'failed');
});

When('the failed job is retried', function () {
  this.jobRetry.output = rel(this.jobRetry, ['job', 'retry', this.jobRetry.failedId]);
});

Then('a new job ID is printed', function () {
  assert.match(this.jobRetry.output, /^job-\S+\n$/);
  this.jobRetry.newId = this.jobRetry.output.trim();
  assert.notStrictEqual(this.jobRetry.newId, this.jobRetry.failedId);
});

Then('the new job is queued with the same working directory, tier and capability', function () {
  const { status, cwd, tier, capability } = listedJob(this.jobRetry, this.jobRetry.newId);
  assert.deepStrictEqual(
    { status, cwd, tier, capability },
    { status: 'queued', cwd: this.jobRetry.workDir, tier: 'cheap', capability: 'builder' },
  );
});

Then('running the new job runs the original command again in that working directory', { timeout: 60000 }, function () {
  rel(this.jobRetry, ['job', 'run', this.jobRetry.newId]);
  assert.strictEqual(commandRuns(this.jobRetry), 'the full prompt\nthe full prompt\n');
});
