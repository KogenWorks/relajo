const { Given, When, Then, After, AfterAll } = require('@cucumber/cucumber');
const assert = require('node:assert/strict');
const { spawnSync } = require('node:child_process');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');

const P = 'redact-only-real-secret-keys:';
const SESSION = 'redact-session-1';
const SAMPLE_KEY = ['sk', 'a1b2'.repeat(5)].join('-');
const PROMPT = `why did <task-notification> show up with ${SAMPLE_KEY} in it`;
const REDACTED_PROMPT = 'why did <task-notification> show up with [REDACTED] in it';

let buildDir;

function relBinary() {
  if (!buildDir) {
    const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'rel-redact-bin-'));
    const built = spawnSync('go', ['build', '-o', path.join(dir, 'rel'), './cmd/rel'], { encoding: 'utf8', timeout: 100000 });
    assert.equal(built.status, 0, `go build ./cmd/rel: ${built.error ?? ''}${built.stderr}`);
    buildDir = dir;
  }
  return path.join(buildDir, 'rel');
}

function rel(session, args, input = '') {
  const result = spawnSync(session.rel, ['--db', session.db, ...args], {
    cwd: session.root, env: session.env, input, encoding: 'utf8', timeout: 30000,
  });
  assert.equal(result.status, 0, `rel ${args.join(' ')}: ${result.error ?? ''}${result.stdout}${result.stderr}`);
  return result.stdout;
}

function shownPrompts(session) {
  return ['list', 'export'].map((command) => {
    const args = command === 'list' ? ['sessions', 'list', '--json'] : ['sessions', 'export'];
    const rows = JSON.parse(rel(session, args));
    const row = rows.find((entry) => entry.id === SESSION);
    assert.ok(row, `got ${JSON.stringify(rows)}, want session ${SESSION}`);
    return { command, prompt: row.first_prompt };
  });
}

After(function () {
  if (this.redaction) fs.rmSync(this.redaction.root, { recursive: true, force: true, maxRetries: 5, retryDelay: 100 });
});

AfterAll(function () {
  if (buildDir) fs.rmSync(buildDir, { recursive: true, force: true });
});

Given(`${P} a claude session`, { timeout: 115000 }, function () {
  const root = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), 'rel-redact-')));
  this.redaction = {
    root,
    rel: relBinary(),
    db: path.join(root, 'relajo.db'),
    env: { HOME: root, PATH: process.env.PATH },
  };
});

When(`${P} the user submits a task notice question holding a real API key`, function () {
  rel(this.redaction, ['hook', 'run', 'user-prompt-submit'], JSON.stringify({
    session_id: SESSION, hook_event_name: 'UserPromptSubmit', cwd: this.redaction.root, prompt: PROMPT,
  }));
});

Then(`${P} the session output shows the word task-notification unchanged`, function () {
  for (const { command, prompt } of shownPrompts(this.redaction)) {
    assert.ok(prompt.includes('<task-notification>'), `sessions ${command}: got ${prompt}, want <task-notification>`);
  }
});

Then(`${P} the session output shows the API key as [REDACTED]`, function () {
  for (const { command, prompt } of shownPrompts(this.redaction)) {
    assert.equal(prompt, REDACTED_PROMPT, `sessions ${command}: got ${prompt}, want ${REDACTED_PROMPT}`);
  }
});
