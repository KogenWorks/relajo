const { Given, When, Then, After } = require('@cucumber/cucumber');
const assert = require('node:assert/strict');
const { execFileSync } = require('node:child_process');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');

const claude = (entrypoint, isSidechain) => [
  { type: 'user', timestamp: '2026-01-01T00:00:00Z', entrypoint, isSidechain, message: { content: 'Do the task' } },
];
const codex = (originator, source) => [
  { type: 'session_meta', timestamp: '2026-01-01T00:00:00Z', payload: { originator, source } },
  { type: 'user_message', timestamp: '2026-01-01T00:00:01Z', payload: { message: 'Do the task' } },
];

const automated = {
  'agent-sidechain': ['.claude/projects/repo/parent/subagents/agent-sidechain.jsonl', claude('cli', true)],
  'claude-headless': ['.claude/projects/repo/claude-headless.jsonl', claude('sdk-cli', false)],
  'codex-exec': ['.codex/sessions/2026/01/01/codex-exec.jsonl', codex('codex_exec', 'exec')],
  'codex-subagent': ['.codex/sessions/2026/01/01/codex-subagent.jsonl', codex('codex-tui', { subagent: 'review' })],
};
const human = {
  'claude-human': ['.claude/projects/repo/claude-human.jsonl', claude('cli', false)],
  'codex-human': ['.codex/sessions/2026/01/01/codex-human.jsonl', codex('codex-tui', 'cli')],
};

function rel(world, ...args) {
  const { root, binary } = world.scanKind;
  return execFileSync(binary, ['--db', path.join(root, 'rel.db'), ...args], {
    encoding: 'utf8',
    env: { ...process.env, HOME: path.join(root, 'home') },
  });
}

function assertKind(world, sessions, kind) {
  for (const id of Object.keys(sessions)) {
    const shown = JSON.parse(rel(world, 'sessions', 'show', id));
    assert.equal(shown.kind, kind, `got kind ${shown.kind} for ${id}, want ${kind}`);
  }
}

Given('a scan-kind home with subagent, headless and human transcripts', { timeout: 180000 }, function () {
  const root = fs.mkdtempSync(path.join(os.tmpdir(), 'rel-kind-'));
  this.scanKind = { root, binary: path.join(root, 'rel') };
  execFileSync('go', ['build', '-o', this.scanKind.binary, './cmd/rel']);
  for (const [file, records] of Object.values({ ...automated, ...human })) {
    const target = path.join(root, 'home', file);
    fs.mkdirSync(path.dirname(target), { recursive: true });
    fs.writeFileSync(target, records.map((record) => JSON.stringify(record) + '\n').join(''));
  }
});

When('the scan-kind home is scanned', function () {
  rel(this, 'sessions', 'scan', '--home', path.join(this.scanKind.root, 'home'));
});

Then('every scan-kind automated session is shown as {string}', function (kind) {
  assertKind(this, automated, kind);
});

Then('every scan-kind human session is shown as {string}', function (kind) {
  assertKind(this, human, kind);
});

Then('the scan-kind list of interactive sessions holds only the human sessions', function () {
  const listed = JSON.parse(rel(this, 'sessions', 'list', '--kind', 'interactive', '--json'));
  assert.deepEqual(listed.map((session) => session.id).sort(), Object.keys(human).sort());
});

After({ tags: '@fix-sessions-scan-kind-classification' }, function () {
  if (this.scanKind) {
    fs.rmSync(this.scanKind.root, { recursive: true, force: true });
  }
});
