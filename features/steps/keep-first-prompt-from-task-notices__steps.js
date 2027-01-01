const { Given, When, Then, After, AfterAll } = require('@cucumber/cucumber');
const assert = require('node:assert/strict');
const { spawnSync } = require('node:child_process');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');

const P = 'keep-first-prompt-from-task-notices:';
const SESSION = 'notice-session-1';
const NOTICE = '<task-notification>\n<task-id>b1</task-id>\n<status>completed</status>\n<summary>Background command finished</summary>\n</task-notification>';

let buildDir;

function relBinary() {
  if (!buildDir) {
    const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'rel-notice-bin-'));
    const built = spawnSync('go', ['build', '-o', path.join(dir, 'rel'), './cmd/rel'], { encoding: 'utf8', timeout: 100000 });
    assert.equal(built.status, 0, `go build ./cmd/rel: ${built.error ?? ''}${built.stderr}`);
    buildDir = dir;
  }
  return path.join(buildDir, 'rel');
}

function rel(world, args, input = '') {
  const result = spawnSync(world.rel, ['--db', world.db, ...args], {
    cwd: world.root, env: world.env, input, encoding: 'utf8', timeout: 30000,
  });
  assert.equal(result.status, 0, `rel ${args.join(' ')}: ${result.error ?? ''}${result.stdout}${result.stderr}`);
  return result.stdout;
}

function submit(world, prompt) {
  rel(world, ['hook', 'run', 'user-prompt-submit'], JSON.stringify({
    session_id: SESSION, hook_event_name: 'UserPromptSubmit', cwd: world.root, prompt,
  }));
}

function scan(world, texts) {
  const dir = path.join(world.root, '.claude', 'projects', 'demo');
  fs.mkdirSync(dir, { recursive: true });
  const lines = texts.map((content) => JSON.stringify({
    type: 'user', timestamp: new Date().toISOString(), message: { role: 'user', content },
  }));
  fs.writeFileSync(path.join(dir, `${SESSION}.jsonl`), `${lines.join('\n')}\n`);
  rel(world, ['sessions', 'scan']);
}

function listedSession(world) {
  const rows = JSON.parse(rel(world, ['sessions', 'list', '--json']));
  const row = rows.find((entry) => entry.id === SESSION);
  assert.ok(row, `got ${JSON.stringify(rows)}, want session ${SESSION}`);
  return row;
}

After(function () {
  if (this.taskNotice) fs.rmSync(this.taskNotice.root, { recursive: true, force: true, maxRetries: 5, retryDelay: 100 });
});

AfterAll(function () {
  if (buildDir) fs.rmSync(buildDir, { recursive: true, force: true });
});

Given(`${P} a claude session`, { timeout: 115000 }, function () {
  const root = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), 'rel-notice-')));
  this.taskNotice = {
    root,
    rel: relBinary(),
    db: path.join(root, 'relajo.db'),
    env: { HOME: root, PATH: process.env.PATH },
  };
});

When(`${P} the user submits {string}`, function (prompt) {
  submit(this.taskNotice, prompt);
});

When(`${P} a task notice arrives`, function () {
  submit(this.taskNotice, NOTICE);
});

When(`${P} a transcript holding a task notice and then {string} is scanned`, function (prompt) {
  scan(this.taskNotice, [NOTICE, prompt]);
});

When(`${P} a transcript holding only a task notice is scanned`, function () {
  scan(this.taskNotice, [NOTICE]);
});

Then(`${P} the session list shows the first prompt {string}`, function (prompt) {
  const row = listedSession(this.taskNotice);
  assert.equal(row.first_prompt, prompt, `got ${row.first_prompt}, want ${prompt}`);
});

Then(`${P} the session list shows no first prompt`, function () {
  const row = listedSession(this.taskNotice);
  assert.equal(row.first_prompt, undefined, `got ${row.first_prompt}, want none`);
});
