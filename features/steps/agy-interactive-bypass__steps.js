const { Given, When, Then, After } = require('@cucumber/cucumber');
const assert = require('node:assert/strict');
const { spawnSync } = require('node:child_process');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const { DatabaseSync } = require('node:sqlite');

const P = 'agy-interactive-bypass:';
const SKIP_FLAG = '--dangerously-skip-permissions';
const SESSION_ID = 'agy-bypass-session';

function rel(world, args) {
  const result = spawnSync(world.rel, ['--db', world.db, ...args], {
    cwd: world.root, env: world.env, input: '', encoding: 'utf8', timeout: 30000,
  });
  assert.equal(result.status, 0, `rel ${args.join(' ')}: exit ${result.status} ${result.error ?? ''}${result.stdout}${result.stderr}`);
  return result.stdout.trim();
}

After(function () {
  if (this.agyBypass) fs.rmSync(this.agyBypass.root, { recursive: true, force: true, maxRetries: 5, retryDelay: 100 });
});

Given(`${P} a configuration with allow_bypass = {word}`, { timeout: 600000 }, function (allow) {
  const root = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), 'agy-bypass-')));
  const world = {
    root,
    rel: path.join(root, 'rel'),
    db: path.join(root, 'relajo.db'),
    env: { HOME: root, PATH: '/usr/bin:/bin' },
  };
  this.agyBypass = world;
  const built = spawnSync('go', ['build', '-o', world.rel, './cmd/rel'], { encoding: 'utf8' });
  assert.equal(built.status, 0, `go build ./cmd/rel: ${built.error ?? ''}${built.stderr}`);
  fs.mkdirSync(path.join(root, '.config', 'relajo'), { recursive: true });
  fs.writeFileSync(path.join(root, '.config', 'relajo', 'config.toml'), `allow_bypass = ${allow}\n[hosts.studio]\nssh = "studio-ssh"\n`);
});

Given(`${P} a stored agy session on {}`, function (host) {
  const world = this.agyBypass;
  const transcript = path.join(world.root, 'agy.jsonl');
  fs.writeFileSync(transcript, `${JSON.stringify({ type: 'assistant', timestamp: new Date().toISOString() })}\n`);
  rel(world, ['sessions', 'add', transcript, '--harness', 'agy', '--id', SESSION_ID]);
  if (host === 'another host') {
    const database = new DatabaseSync(world.db);
    try {
      database.exec('PRAGMA busy_timeout = 10000');
      database.prepare("UPDATE sessions SET host = 'studio' WHERE id = ?").run(SESSION_ID);
    } finally {
      database.close();
    }
  }
});

When(`${P} I print the command that opens an agy session`, function () {
  this.agyBypass.printed = rel(this.agyBypass, ['sessions', 'open', 'agy', '--print']);
});

When(`${P} I print the command that resumes that session`, function () {
  this.agyBypass.printed = rel(this.agyBypass, ['sessions', 'resume', SESSION_ID, '--print']);
});

Then(`${P} the command includes ${SKIP_FLAG}`, function () {
  const { printed } = this.agyBypass;
  assert.ok(printed.includes(SKIP_FLAG), `got ${printed}, want ${SKIP_FLAG}`);
});

Then(`${P} the command omits ${SKIP_FLAG}`, function () {
  const { printed } = this.agyBypass;
  assert.match(printed, /\bagy\b/);
  assert.ok(!printed.includes(SKIP_FLAG), `got ${printed}, want no ${SKIP_FLAG}`);
});

Then(`${P} the command runs locally`, function () {
  const { printed } = this.agyBypass;
  assert.ok(printed.startsWith(`agy --conversation ${SESSION_ID}`), `got ${printed}, want a local agy command`);
});

Then(`${P} the command runs over SSH`, function () {
  const { printed } = this.agyBypass;
  assert.ok(printed.startsWith('ssh -t studio-ssh '), `got ${printed}, want an ssh command`);
});
