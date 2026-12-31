const { Given, When, Then, After } = require('@cucumber/cucumber');
const assert = require('node:assert/strict');
const { execFileSync } = require('node:child_process');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');

function sessionCatalog(world) {
  if (!world.sessionCatalog) {
    const root = fs.mkdtempSync(path.join(os.tmpdir(), 'rel-scan-'));
    const binary = path.join(root, 'rel');
    execFileSync('go', ['build', '-o', binary, './cmd/rel']);
    world.sessionCatalog = { root, binary, home: path.join(root, 'home'), expected: [] };
  }
  return world.sessionCatalog;
}

function rel(world, ...args) {
  const { root, binary, home } = sessionCatalog(world);
  return execFileSync(binary, ['--db', path.join(root, 'rel.db'), ...args], {
    encoding: 'utf8',
    env: { ...process.env, HOME: home },
  });
}

function writeTranscript(world, relativePath, records) {
  const file = path.join(sessionCatalog(world).home, relativePath);
  fs.mkdirSync(path.dirname(file), { recursive: true });
  fs.writeFileSync(file, records.map((record) => JSON.stringify(record) + '\n').join(''));
}

function claudePrompt(text) {
  return { type: 'user', timestamp: '2026-01-01T00:00:00Z', message: { content: text } };
}

Given('a home directory with claude, codex and agy transcripts', { timeout: 180000 }, function () {
  writeTranscript(this, '.claude/projects/repo/claude-one.jsonl', [claudePrompt('Fix the parser')]);
  writeTranscript(this, '.codex/sessions/2026/01/01/codex-one.jsonl', [
    { type: 'user_message', timestamp: '2026-01-01T00:00:00Z', payload: { message: 'Fix the lexer' } },
  ]);
  const agyRecords = [
    { step_index: 0, source: 'USER_EXPLICIT', type: 'USER_INPUT', status: 'DONE', created_at: '2026-01-01T00:00:00Z', content: 'Fix the printer' },
  ];
  for (const id of ['agy-one', 'agy-two']) {
    const logs = `.gemini/antigravity-cli/brain/${id}/.system_generated/logs`;
    for (const name of ['transcript.jsonl', 'transcript_full.jsonl', 'chunks/transcript/00000000.jsonl', 'chunks/transcript_full/00000000.jsonl']) {
      writeTranscript(this, `${logs}/${name}`, agyRecords);
    }
  }
  sessionCatalog(this).expected = [
    ['claude-one', 'claude'],
    ['codex-one', 'codex'],
    ['agy-one', 'agy'],
    ['agy-two', 'agy'],
  ];
});

Given('a home directory with a claude transcript mentioning commit f04953a7', { timeout: 180000 }, function () {
  writeTranscript(this, '.claude/projects/repo/pointer-one.jsonl', [
    claudePrompt('Ship the change'),
    { type: 'assistant', timestamp: '2026-01-01T00:00:05Z', message: { content: [{ type: 'text', text: 'Saved as commit f04953a7' }] } },
  ]);
});

When('I scan that home for sessions', function () {
  rel(this, 'sessions', 'scan', '--home', sessionCatalog(this).home);
});

Then('listing sessions shows every seeded session under its harness', function () {
  const lines = rel(this, 'sessions', 'list').trim().split('\n');
  const { expected } = sessionCatalog(this);
  for (const [id, harness] of expected) {
    assert.ok(
      lines.some((line) => line.includes(id) && line.includes(`harness=${harness}`)),
      `got listing ${JSON.stringify(lines)}, want ${id} under harness=${harness}`,
    );
  }
  assert.equal(lines.filter((line) => line.includes('harness=')).length, expected.length, `got listing ${JSON.stringify(lines)}`);
});

Then('inspecting the session shows the pointer {string}', function (pointer) {
  const shown = JSON.parse(rel(this, 'sessions', 'show', 'pointer-one'));
  assert.ok((shown.pointers || []).includes(pointer), `got pointers ${JSON.stringify(shown.pointers)}, want ${pointer}`);
});

Then('searching for {string} returns that session', function (query) {
  const found = rel(this, 'sessions', 'find', query);
  assert.ok(found.includes('pointer-one'), `got ${JSON.stringify(found)}, want pointer-one`);
});

After(function () {
  if (this.sessionCatalog) {
    fs.rmSync(this.sessionCatalog.root, { recursive: true, force: true });
  }
});
