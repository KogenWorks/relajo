const { Given, When, Then, After, BeforeAll, AfterAll } = require('@cucumber/cucumber');
const assert = require('assert');
const fs = require('fs');
const os = require('os');
const path = require('path');
const { spawnSync } = require('child_process');

let buildDir;
let binary;

BeforeAll({ timeout: 600000 }, function () {
  buildDir = fs.mkdtempSync(path.join(os.tmpdir(), 'rel-skip-sessions-bin-'));
  binary = path.join(buildDir, 'rel');
  const built = spawnSync('go', ['build', '-o', binary, './cmd/rel'], { encoding: 'utf8' });
  assert.strictEqual(built.status, 0, built.stderr);
});

AfterAll(function () {
  fs.rmSync(buildDir, { recursive: true, force: true });
});

After(function () {
  if (this.skipSessions) {
    fs.rmSync(this.skipSessions.root, { recursive: true, force: true });
  }
});

function runRel(state, args) {
  return spawnSync(binary, ['--db', state.db, ...args], {
    cwd: state.root,
    env: state.env,
    encoding: 'utf8',
    timeout: 30000,
  });
}

function mustRunRel(state, args) {
  const result = runRel(state, args);
  assert.strictEqual(result.status, 0, `rel ${args.join(' ')}: got ${result.stdout}${result.stderr}, want success`);
}

Given('a skip-sessions catalog holding {int} sessions, one of them unreadable', function (count) {
  const root = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), 'rel-skip-sessions-')));
  const home = path.join(root, 'home');
  fs.mkdirSync(path.join(home, '.config', 'relajo'), { recursive: true });
  const state = { root, db: path.join(root, 'relajo.db'), env: { HOME: home, PATH: '/usr/bin:/bin' } };
  this.skipSessions = state;
  mustRunRel(state, ['host', 'list']);
  const { DatabaseSync } = require('node:sqlite');
  const db = new DatabaseSync(state.db);
  db.exec('BEGIN');
  const insert = db.prepare('INSERT INTO sessions (id, harness, created_at, updated_at) VALUES (?, ?, ?, ?)');
  for (let i = 1; i < count; i++) {
    insert.run(`session-${i}`, 'claude', 1, 1);
  }
  insert.run('session-unreadable', 'claude', 'not-a-time', 1);
  db.exec('COMMIT');
  db.close();
});

Given('a skip-sessions local capability {string} limit {int}', function (name, limit) {
  mustRunRel(this.skipSessions, ['capability', 'add', name, '--max', String(limit)]);
});

Given('a skip-sessions configured host {string} with capability {string} limit {int}', function (host, capability, limit) {
  const config = `[hosts.${host}]\nssh = "bot@${host}"\ncapabilities = ["${capability}"]\n[hosts.${host}.limits]\n${capability} = ${limit}\n`;
  fs.writeFileSync(path.join(this.skipSessions.env.HOME, '.config', 'relajo', 'config.toml'), config);
});

When('I run skip-sessions {string}', function (command) {
  this.skipSessions.result = runRel(this.skipSessions, command.split(' '));
});

Then('the skip-sessions command succeeds', function () {
  const { status, stdout, stderr } = this.skipSessions.result;
  assert.strictEqual(status, 0, `got status ${status} ${stdout}${stderr}, want 0`);
});

Then('the skip-sessions output includes {string}', function (fragment) {
  const { stdout } = this.skipSessions.result;
  assert.ok(stdout.includes(fragment), `got ${stdout}, want ${fragment}`);
});
