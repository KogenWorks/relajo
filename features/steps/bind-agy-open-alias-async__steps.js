const { Given, When, Then, BeforeAll, AfterAll, After } = require('@cucumber/cucumber');
const assert = require('node:assert/strict');
const { spawnSync } = require('node:child_process');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');

const P = 'bind-agy-open-alias-async:';

const agyStub = `#!${process.execPath}
const { spawnSync } = require('node:child_process');
const fs = require('node:fs');
const path = require('node:path');

const run = (command, input) => {
  const result = spawnSync('/bin/sh', ['-c', command], { input, encoding: 'utf8' });
  if (result.status !== 0) throw new Error(command + ': ' + result.stdout + result.stderr);
  return result.stdout;
};
const hooks = JSON.parse(fs.readFileSync(path.join(process.env.HOME, '.gemini', 'config', 'hooks.json'), 'utf8'));
fs.writeFileSync(process.env.STUB_ALIASES_BEFORE, run('rel sessions alias list'));
fs.writeFileSync(process.env.STUB_LAUNCH_ENV, JSON.stringify(process.env));
run(hooks.relajo.PreInvocation[0].command, JSON.stringify({ conversationId: process.env.STUB_CONVERSATION }));
`;

let buildDir;

BeforeAll({ timeout: 600000 }, function () {
  buildDir = fs.mkdtempSync(path.join(os.tmpdir(), 'rel-agy-alias-bin-'));
  const built = spawnSync('go', ['build', '-o', path.join(buildDir, 'rel'), './cmd/rel'], { encoding: 'utf8' });
  assert.equal(built.status, 0, built.stderr);
  fs.writeFileSync(path.join(buildDir, 'agy'), agyStub, { mode: 0o755 });
});

AfterAll(function () {
  fs.rmSync(buildDir, { recursive: true, force: true });
});

After(function () {
  if (this.agyAlias) fs.rmSync(this.agyAlias.root, { recursive: true, force: true, maxRetries: 10, retryDelay: 200 });
});

function rel(world, args, env = world.env) {
  const result = spawnSync(path.join(buildDir, 'rel'), ['--db', world.db, ...args], {
    cwd: world.root, env, input: '', encoding: 'utf8', timeout: 60000,
  });
  assert.equal(result.status, 0, `got exit ${result.status} from rel ${args.join(' ')}: ${result.stdout}${result.stderr}, want 0`);
  return result.stdout;
}

Given(`${P} rel with global agy hooks installed`, { timeout: 60000 }, function () {
  const root = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), 'rel-agy-alias-')));
  const db = path.join(root, 'relajo.db');
  fs.mkdirSync(path.join(root, '.config', 'relajo'), { recursive: true });
  fs.writeFileSync(path.join(root, '.config', 'relajo', 'config.toml'), `db = "${db}"\n`);
  this.agyAlias = { root, db, env: { HOME: root, PATH: `${buildDir}:/usr/bin:/bin` }, launches: {} };
  rel(this.agyAlias, ['hook', 'install', 'agy', '--global']);
});

function open(world, alias, conversation) {
  const before = path.join(world.root, `${conversation}.before`);
  const launchEnv = path.join(world.root, `${conversation}.env`);
  rel(world, ['sessions', 'open', 'agy', '--alias', alias], {
    ...world.env, STUB_CONVERSATION: conversation, STUB_ALIASES_BEFORE: before, STUB_LAUNCH_ENV: launchEnv,
  });
  world.launches[conversation] = { before, launchEnv };
  world.first ??= conversation;
}

Given(`${P} I open an agy session with alias {string} that starts conversation {string}`, { timeout: 60000 }, function (alias, conversation) {
  open(this.agyAlias, alias, conversation);
});

When(`${P} the first launch runs another hook for conversation {string}`, { timeout: 60000 }, function (conversation) {
  const world = this.agyAlias;
  const env = JSON.parse(fs.readFileSync(world.launches[world.first].launchEnv, 'utf8'));
  const result = spawnSync(path.join(buildDir, 'rel'), ['--db', world.db, 'hook', 'run', 'pre-invocation'], {
    cwd: world.root, env, input: JSON.stringify({ conversationId: conversation }), encoding: 'utf8', timeout: 60000,
  });
  assert.equal(result.status, 0, `got exit ${result.status}: ${result.stdout}${result.stderr}, want 0`);
});

Then(`${P} alias {string} did not exist before the first hook`, function (alias) {
  const world = this.agyAlias;
  const listed = fs.readFileSync(world.launches[world.first].before, 'utf8');
  assert.ok(!listed.includes(alias), `got ${listed}, want no alias ${alias}`);
});

Then(`${P} alias {string} names session {string}`, { timeout: 60000 }, function (alias, session) {
  const listed = rel(this.agyAlias, ['sessions', 'alias', 'list']);
  const lines = listed.split('\n').filter((line) => line.includes(alias));
  assert.equal(lines.length, 1, `got ${listed}, want one line for ${alias}`);
  assert.ok(lines[0].includes(`session=${session} `), `got ${lines[0]}, want session=${session}`);
});
