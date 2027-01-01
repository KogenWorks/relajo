const { Given, When, Then, After, BeforeAll, AfterAll } = require('@cucumber/cucumber');
const assert = require('assert');
const fs = require('fs');
const os = require('os');
const path = require('path');
const { spawnSync } = require('child_process');

let buildDir;
let relBinary;

BeforeAll({ timeout: 600000 }, function () {
  buildDir = fs.mkdtempSync(path.join(os.tmpdir(), 'rel-paths-bin-'));
  relBinary = path.join(buildDir, 'rel');
  const built = spawnSync('go', ['build', '-o', relBinary, './cmd/rel'], { encoding: 'utf8' });
  assert.strictEqual(built.status, 0, built.stderr);
});

AfterAll(function () {
  if (buildDir) fs.rmSync(buildDir, { recursive: true, force: true });
});

After(function () {
  if (this.emptyPaths) fs.rmSync(this.emptyPaths.root, { recursive: true, force: true });
});

function rel(world, args) {
  const res = spawnSync(relBinary, ['--db', world.dbPath, ...args], {
    cwd: world.root,
    env: world.env,
    encoding: 'utf8',
    timeout: 30000,
  });
  assert.strictEqual(res.status, 0, `${args.join(' ')}: ${res.stdout}${res.stderr}`);
  return res.stdout;
}

function runAndWait(world, script) {
  const id = rel(world, ['job', 'add', '--capability', 'local', '--cwd', world.root, '--', 'sh', '-c', script]).trim();
  rel(world, ['job', 'run', id]);
  world.waitText = rel(world, ['job', 'wait', id, '--timeout', '10s']);
}

function fieldValue(text, name) {
  const match = text.match(new RegExp(`(?:^|\\s)${name}=(\\S+)`));
  assert.ok(match, `missing ${name}: ${text}`);
  return match[1];
}

Given('a relajo job queue for checking output path fields', function () {
  const root = fs.mkdtempSync(path.join(os.tmpdir(), 'rel-paths-'));
  const configPath = path.join(root, 'config.toml');
  fs.writeFileSync(configPath, '[capabilities]\nlocal = 1\n');
  const env = { ...process.env, HOME: root, RELAJO_CONFIG: configPath, RELAJO_DB: path.join(root, 'rel.db') };
  delete env.RELAJO_SESSION;
  delete env.CLAUDE_CODE_SESSION_ID;
  this.emptyPaths = { root, env, dbPath: env.RELAJO_DB, waitText: '' };
});

When('a job writing {string} to stdout and nothing to stderr runs and is waited for', { timeout: 60000 }, function (output) {
  runAndWait(this.emptyPaths, `printf %s ${output}`);
});

When('a job writing a {int} character result and {string} to stderr runs and is waited for', { timeout: 60000 }, function (length, errorLine) {
  runAndWait(this.emptyPaths, `printf '%0${length}d' 0; printf %s ${errorLine} >&2`);
});

Then('the wait output reports the job as finished', function () {
  assert.match(this.emptyPaths.waitText, /status=finished/);
});

Then('the wait output has no error_path field', function () {
  assert.ok(!this.emptyPaths.waitText.includes('error_path='), this.emptyPaths.waitText);
});

Then('the wait output has no answer_path field', function () {
  assert.ok(!this.emptyPaths.waitText.includes('answer_path='), this.emptyPaths.waitText);
});

Then('the answer_path field names a file holding the full {int} character result', function (length) {
  const answerPath = fieldValue(this.emptyPaths.waitText, 'answer_path');
  assert.strictEqual(fs.readFileSync(answerPath, 'utf8'), '0'.repeat(length));
});

Then('the error_path field names a file holding {string}', function (errorLine) {
  const errorPath = fieldValue(this.emptyPaths.waitText, 'error_path');
  assert.strictEqual(fs.readFileSync(errorPath, 'utf8'), errorLine);
});
