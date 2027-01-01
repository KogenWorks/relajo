const { Given, When, Then, After, BeforeAll, AfterAll } = require('@cucumber/cucumber');
const assert = require('assert');
const fs = require('fs');
const os = require('os');
const path = require('path');
const { spawnSync } = require('child_process');

let cliFlagsBuildDir;
let cliFlagsRelBinary;

BeforeAll({ timeout: 600000 }, function () {
  cliFlagsBuildDir = fs.mkdtempSync(path.join(os.tmpdir(), 'rel-cli-flags-bin-'));
  cliFlagsRelBinary = path.join(cliFlagsBuildDir, 'rel');
  const built = spawnSync('go', ['build', '-o', cliFlagsRelBinary, './cmd/rel'], { encoding: 'utf8' });
  assert.strictEqual(built.status, 0, built.stderr);
});

AfterAll(function () {
  if (cliFlagsBuildDir) fs.rmSync(cliFlagsBuildDir, { recursive: true, force: true });
});

After(function () {
  const world = this.cliExitCodesAndFlags;
  if (!world) return;
  fs.rmSync(world.root, { recursive: true, force: true, maxRetries: 10, retryDelay: 200 });
});

function initCliFlagsWorld(ctx) {
  if (ctx.cliExitCodesAndFlags) return ctx.cliExitCodesAndFlags;
  const root = fs.mkdtempSync(path.join(os.tmpdir(), 'rel-cli-flags-'));
  const home = path.join(root, 'home');
  const work = path.join(root, 'work');
  const dbPath = path.join(root, 'rel.db');
  const configPath = path.join(root, 'config.toml');
  fs.mkdirSync(home, { recursive: true });
  fs.mkdirSync(work, { recursive: true });
  fs.writeFileSync(configPath, '[capabilities]\ndefault = 2\n');
  const env = {
    ...process.env,
    HOME: home,
    RELAJO_DB: dbPath,
    RELAJO_CONFIG: configPath,
  };
  ctx.cliExitCodesAndFlags = { root, home, work, dbPath, configPath, env };
  return ctx.cliExitCodesAndFlags;
}

function runRel(world, args) {
  return spawnSync(cliFlagsRelBinary, args, {
    cwd: world.work,
    env: world.env,
    encoding: 'utf8',
    timeout: 30000,
  });
}

function runRelDB(world, args) {
  return runRel(world, ['--db', world.dbPath, ...args]);
}

function sqlExec(dbPath, query) {
  const res = spawnSync('sqlite3', [dbPath, query], { encoding: 'utf8' });
  assert.strictEqual(res.status, 0, res.stderr || res.stdout);
  return res.stdout.trim();
}

function addDefaultCapabilityAndJob(world, commandArgs) {
  const cap = runRelDB(world, ['capability', 'add', 'default', '--max', '2']);
  assert.strictEqual(cap.status, 0, cap.stdout + cap.stderr);
  const added = runRelDB(world, ['job', 'add', '--capability', 'default', '--cwd', world.work, '--', ...commandArgs]);
  assert.strictEqual(added.status, 0, added.stdout + added.stderr);
  return added.stdout.trim();
}

Given('a temporary rel workspace with a failed job', function () {
  const world = initCliFlagsWorld(this);
  world.failedJobId = addDefaultCapabilityAndJob(world, ['sh', '-c', 'echo boom; exit 2']);
  const ran = runRelDB(world, ['job', 'run', world.failedJobId]);
  assert.strictEqual(ran.status, 0, ran.stdout + ran.stderr);
});

When('I run rel job wait on the failed job', function () {
  const world = this.cliExitCodesAndFlags;
  world.waitFailed = runRelDB(world, ['job', 'wait', world.failedJobId, '--timeout', '2s']);
});

Then('the command exits with a non-zero exit code and prints the failure summary', function () {
  const world = this.cliExitCodesAndFlags;
  const res = world.waitFailed;
  assert.notStrictEqual(res.status, 0, `expected non-zero exit, got 0; out=${res.stdout} err=${res.stderr}`);
  assert.ok(res.stdout.includes(world.failedJobId), res.stdout);
  assert.ok(res.stdout.includes('status=failed'), res.stdout);
  assert.ok(res.stdout.includes('exit_code=2'), res.stdout);
});

Given('a temporary rel workspace with a running job', function () {
  const world = initCliFlagsWorld(this);
  world.runningJobId = addDefaultCapabilityAndJob(world, ['sleep', '60']);
  sqlExec(world.dbPath, `UPDATE jobs SET status = 'running' WHERE id = '${world.runningJobId}';`);
});

When('I run rel job wait on the running job with a short timeout', function () {
  const world = this.cliExitCodesAndFlags;
  world.waitTimedOut = runRelDB(world, ['job', 'wait', world.runningJobId, '--timeout', '200ms']);
});

Then('the command exits with a non-zero exit code and prints the timeout message', function () {
  const world = this.cliExitCodesAndFlags;
  const res = world.waitTimedOut;
  assert.notStrictEqual(res.status, 0, `expected non-zero exit, got 0; out=${res.stdout} err=${res.stderr}`);
  assert.ok(res.stdout.includes('timed out after 200ms'), res.stdout);
  assert.ok(res.stdout.includes(world.runningJobId), res.stdout);
});

When('I run rel with --version and with version', function () {
  const world = initCliFlagsWorld(this);
  world.versionFlag = runRel(world, ['--version']);
  world.versionSub = runRel(world, ['version']);
});

Then('both version outputs match and --version exits with code 0', function () {
  const world = this.cliExitCodesAndFlags;
  assert.strictEqual(world.versionSub.status, 0, world.versionSub.stdout + world.versionSub.stderr);
  assert.strictEqual(world.versionFlag.status, 0, world.versionFlag.stdout + world.versionFlag.stderr);
  assert.strictEqual(world.versionFlag.stdout, world.versionSub.stdout);
});

Given('a temporary rel workspace with a capability, job, and session', function () {
  const world = initCliFlagsWorld(this);
  world.jsonJobId = addDefaultCapabilityAndJob(world, ['true']);
  const transcript = path.join(world.root, 'session.jsonl');
  fs.writeFileSync(transcript, `${JSON.stringify({ type: 'assistant', timestamp: new Date().toISOString() })}\n`);
  const addedSess = runRelDB(world, ['sessions', 'add', transcript, '--harness', 'claude', '--id', 'sess-cli-json']);
  assert.strictEqual(addedSess.status, 0, addedSess.stdout + addedSess.stderr);
});

When('I run fleet, sessions list, and job list with --json', function () {
  const world = this.cliExitCodesAndFlags;
  world.jsonResults = [
    { name: 'fleet --json', res: runRelDB(world, ['fleet', '--json', '--local']), kind: 'object' },
    { name: 'sessions list --json', res: runRelDB(world, ['sessions', 'list', '--json']), kind: 'array' },
    { name: 'job list --json', res: runRelDB(world, ['job', 'list', '--json']), kind: 'array' },
  ];
});

Then('each --json command outputs valid JSON and exits with code 0', function () {
  const world = this.cliExitCodesAndFlags;
  for (const item of world.jsonResults) {
    assert.strictEqual(item.res.status, 0, `${item.name} exit=${item.res.status} out=${item.res.stdout} err=${item.res.stderr}`);
    const parsed = JSON.parse(item.res.stdout);
    if (item.kind === 'array') {
      assert.ok(Array.isArray(parsed), `${item.name} expected JSON array, got ${typeof parsed}`);
      assert.ok(parsed.length >= 1, `${item.name} expected non-empty array`);
    } else {
      assert.ok(parsed && typeof parsed === 'object' && !Array.isArray(parsed), `${item.name} expected JSON object`);
      assert.ok(Array.isArray(parsed.hosts), `${item.name} missing hosts array`);
    }
  }
});
