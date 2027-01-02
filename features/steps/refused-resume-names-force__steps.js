const { Given, When, Then, Before, After } = require('@cucumber/cucumber');
const assert = require('assert');
const fs = require('fs');
const os = require('os');
const path = require('path');
const { spawnSync } = require('child_process');

const tags = '@refused-resume-names-force';

Before({ tags, timeout: 600000 }, function () {
  const root = fs.mkdtempSync(path.join(os.tmpdir(), 'rel-refused-resume-'));
  const world = {
    root,
    home: path.join(root, 'home'),
    bin: path.join(root, 'bin'),
    work: path.join(root, 'work'),
    db: path.join(root, 'relajo.db'),
    log: path.join(root, 'calls.jsonl'),
    rel: path.join(root, 'rel'),
  };
  this.refusedResume = world;
  for (const dir of [world.home, world.bin, world.work]) fs.mkdirSync(dir);
  const built = spawnSync('go', ['build', '-o', world.rel, './cmd/rel'], { encoding: 'utf8' });
  assert.strictEqual(built.status, 0, built.stderr);
  const script = `#!${process.execPath}\nrequire('fs').appendFileSync(${JSON.stringify(world.log)}, JSON.stringify(process.argv.slice(2)) + '\\n');\n`;
  fs.writeFileSync(path.join(world.bin, 'claude'), script, { mode: 0o755 });
});

After({ tags }, function () {
  fs.rmSync(this.refusedResume.root, { recursive: true, force: true, maxRetries: 10, retryDelay: 100 });
});

function rel(world, ...args) {
  const env = Object.fromEntries(Object.entries(process.env).filter(([key]) => !key.startsWith('RELAJO_')));
  env.HOME = world.home;
  env.PATH = world.bin + path.delimiter + env.PATH;
  return spawnSync(world.rel, ['--db', world.db, ...args], { cwd: world.work, env, encoding: 'utf8', input: '', timeout: 60000 });
}

function relSucceeds(world, ...args) {
  const result = rel(world, ...args);
  assert.strictEqual(result.status, 0, `got exit ${result.status}: ${result.stdout}${result.stderr}, want 0`);
}

Given('an expired claude session with id {string} and alias {string}', function (id, alias) {
  const world = this.refusedResume;
  world.sessionId = id;
  const transcript = path.join(world.work, 'transcript.jsonl');
  const timestamp = new Date(Date.now() - 65 * 60000).toISOString();
  fs.writeFileSync(transcript, JSON.stringify({ type: 'assistant', timestamp }) + '\n');
  relSucceeds(world, 'sessions', 'add', transcript, '--harness', 'claude', '--id', id);
  relSucceeds(world, 'sessions', 'alias', 'set', alias, id);
});

When('the expired session is resumed with {string}', function (args) {
  const world = this.refusedResume;
  world.result = rel(world, 'sessions', 'resume', ...args.split(' '));
});

Then('the expired resume is refused with exit status {int}', function (status) {
  const { result, log } = this.refusedResume;
  const output = result.stdout + result.stderr;
  assert.strictEqual(result.status, status, `got exit ${result.status}: ${output}, want ${status}`);
  assert.ok(output.includes('session cache expired'), `got ${output}, want the expired cache refusal`);
  assert.ok(!fs.existsSync(log), 'got a harness launch, want none');
});

Then('the refusal says the whole history will be sent again without the prompt cache', function () {
  const { stdout, stderr } = this.refusedResume.result;
  assert.match(stdout + stderr, /whole history again without the prompt cache/);
});

Then('the refusal contains {string}', function (command) {
  const { stdout, stderr } = this.refusedResume.result;
  assert.ok((stdout + stderr).includes(command), `got ${stdout}${stderr}, want ${command}`);
});

Then('the expired session is resumed in the harness', function () {
  const { result, log, sessionId } = this.refusedResume;
  assert.strictEqual(result.status, 0, `got exit ${result.status}: ${result.stdout}${result.stderr}, want 0`);
  assert.ok(fs.existsSync(log), 'got no harness launch, want one');
  const calls = fs.readFileSync(log, 'utf8').trim().split('\n').map((line) => JSON.parse(line));
  assert.strictEqual(calls.length, 1, `got ${JSON.stringify(calls)}, want one launch`);
  assert.ok(calls[0].includes(sessionId), `got ${JSON.stringify(calls[0])}, want ${sessionId}`);
});
