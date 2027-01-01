const { Given, When, Then, Before, After } = require('@cucumber/cucumber');
const assert = require('assert');
const fs = require('fs');
const os = require('os');
const path = require('path');
const { spawnSync } = require('child_process');

const tags = '@cold-session-resume-force';

Before({ tags, timeout: 600000 }, function () {
  const root = fs.mkdtempSync(path.join(os.tmpdir(), 'rel-cold-force-'));
  const world = {
    root,
    home: path.join(root, 'home'),
    bin: path.join(root, 'bin'),
    work: path.join(root, 'work'),
    db: path.join(root, 'relajo.db'),
    log: path.join(root, 'calls.jsonl'),
    rel: path.join(root, 'rel'),
  };
  this.coldResume = world;
  for (const dir of [world.home, world.bin, world.work]) fs.mkdirSync(dir);
  const built = spawnSync('go', ['build', '-o', world.rel, './cmd/rel'], { encoding: 'utf8' });
  assert.strictEqual(built.status, 0, built.stderr);
  for (const harness of ['claude', 'codex', 'agy']) {
    const script = `#!${process.execPath}\nrequire('fs').appendFileSync(${JSON.stringify(world.log)}, JSON.stringify({ harness: ${JSON.stringify(harness)}, args: process.argv.slice(2) }) + '\\n');\n`;
    fs.writeFileSync(path.join(world.bin, harness), script, { mode: 0o755 });
  }
});

After({ tags }, function () {
  fs.rmSync(this.coldResume.root, { recursive: true, force: true, maxRetries: 10, retryDelay: 100 });
});

function rel(world, ...args) {
  const env = Object.fromEntries(Object.entries(process.env).filter(([key]) => !key.startsWith('RELAJO_')));
  env.HOME = world.home;
  env.PATH = world.bin + path.delimiter + env.PATH;
  return spawnSync(world.rel, ['--db', world.db, ...args], { cwd: world.work, env, encoding: 'utf8', input: '', timeout: 60000 });
}

function launches(world) {
  if (!fs.existsSync(world.log)) return [];
  return fs.readFileSync(world.log, 'utf8').trim().split('\n').map((line) => JSON.parse(line));
}

Given(/^a cold (claude|codex|agy) session last active (\d+) minutes ago$/, function (harness, minutes) {
  const world = this.coldResume;
  world.sessionId = `cold-${harness}-1`;
  const transcript = path.join(world.work, 'transcript.jsonl');
  const timestamp = new Date(Date.now() - Number(minutes) * 60000).toISOString();
  fs.writeFileSync(transcript, JSON.stringify({ type: 'assistant', timestamp }) + '\n');
  const added = rel(world, 'sessions', 'add', transcript, '--harness', harness, '--id', world.sessionId);
  assert.strictEqual(added.status, 0, added.stdout + added.stderr);
});

When('I try to resume the cold session with flags {string}', function (flags) {
  const world = this.coldResume;
  world.result = rel(world, 'sessions', 'resume', world.sessionId, ...flags.split(' ').filter(Boolean));
});

Then('the cold resume is refused because the session cache expired', function () {
  const { status, stdout, stderr } = this.coldResume.result;
  assert.notStrictEqual(status, 0, stdout + stderr);
  assert.match(stdout + stderr, /session cache expired/);
});

Then('the cold resume succeeds without error', function () {
  const { status, stdout, stderr } = this.coldResume.result;
  assert.strictEqual(status, 0, stdout + stderr);
});

Then(/^the (claude|codex|agy) harness was not launched for the cold session$/, function (harness) {
  assert.deepStrictEqual(launches(this.coldResume), [], harness);
});

Then(/^the (claude|codex|agy) harness was launched once for the cold session$/, function (harness) {
  const calls = launches(this.coldResume);
  assert.strictEqual(calls.length, 1, JSON.stringify(calls));
  assert.strictEqual(calls[0].harness, harness);
  assert.ok(calls[0].args.includes(this.coldResume.sessionId), JSON.stringify(calls[0]));
});
