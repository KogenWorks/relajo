const { Given, When, Then, After } = require('@cucumber/cucumber');
const assert = require('assert');
const fs = require('fs');
const os = require('os');
const path = require('path');
const { execFileSync } = require('child_process');

const commit = '1a2b3c4d5e';

function rel(world, args, input) {
  return execFileSync(world.bin, ['--db', path.join(world.dir, 'rel.db'), ...args], {
    cwd: world.dir,
    env: { HOME: world.dir, PATH: process.env.PATH },
    input,
    encoding: 'utf8',
    timeout: 60000,
  });
}

function say(type, content) {
  const message = type === 'assistant' ? { content: [{ type: 'text', text: content }] } : { content };
  return JSON.stringify({ type, message });
}

function child(world, lines) {
  world.dir = fs.mkdtempSync(path.join(os.tmpdir(), 'digest-'));
  world.bin = path.join(world.dir, 'rel');
  execFileSync('go', ['build', '-o', world.bin, './cmd/rel'], {
    env: { ...process.env, CGO_ENABLED: '0' },
    timeout: 110000,
  });
  const transcript = path.join(world.dir, 'child.jsonl');
  fs.writeFileSync(transcript, lines.join('\n') + '\n');
  rel(world, ['sessions', 'add', transcript, '--harness', 'claude', '--id', 'child-1']);
  rel(world, ['sessions', 'import'], JSON.stringify([{ id: 'child-1', harness: 'claude', parent_session_id: 'parent-1' }]));
}

After(function () {
  if (this.dir) fs.rmSync(this.dir, { recursive: true, force: true });
});

Given('bound-child-summary-digest-size: a child with a long prompt from its parent, {int} intermediate turns and the final answer {string}', { timeout: 120000 }, function (turns, answer) {
  const lines = [say('user', 'PARENTPROMPT ' + 'rework the catalog. '.repeat(100))];
  lines.push(say('assistant', `INTERMEDIATE 0 made commit ${commit} in runner/catalog.go`));
  for (let i = 1; i < turns; i++) lines.push(say('assistant', `INTERMEDIATE ${i} still working`));
  lines.push(say('user', 'PARENTFOLLOWUP finish it'));
  lines.push(say('assistant', answer));
  child(this, lines);
});

Given('bound-child-summary-digest-size: a child whose final answer starts with {string} and runs past {int} bytes, with a commit and {int} file pointers', { timeout: 120000 }, function (start, bytes, files) {
  this.files = Array.from({ length: files }, (_, i) => `runner/generated_source_file_number_${i}.go`);
  const answer = start + ' ' + 'é'.repeat(bytes);
  child(this, [
    say('user', 'PARENTPROMPT touch many files'),
    say('assistant', `INTERMEDIATE made commit ${commit} touching ${this.files.join(' ')}`),
    say('user', 'PARENTFOLLOWUP report'),
    say('assistant', answer),
  ]);
});

When('bound-child-summary-digest-size: the child is summarized', function () {
  rel(this, ['sessions', 'summarize', 'child-1']);
});

Then('bound-child-summary-digest-size: the parent receives one child_summary of at most {int} bytes', function (limit) {
  const found = rel(this, ['--jsonl', 'message', 'list', '--full', '--session', 'parent-1'])
    .split('\n')
    .filter(Boolean)
    .map((line) => JSON.parse(line).message)
    .filter((message) => message && message.startsWith('sender=child-1 '));
  assert.strictEqual(found.length, 1, `messages from the child: got ${found.length}, want 1`);
  const quoted = found[0].slice(found[0].indexOf(' text=') + ' text='.length);
  assert.ok(!/\\x[0-9a-f]{2}/.test(quoted), `the digest is not valid UTF-8: ${quoted}`);
  this.digest = JSON.parse(quoted);
  const size = Buffer.byteLength(this.digest);
  assert.ok(size <= limit, `digest size: got ${size} bytes, want at most ${limit}: ${this.digest}`);
});

Then('bound-child-summary-digest-size: the digest states an outcome, {string} and the pointer {string}', function (answer, pointer) {
  for (const want of ['outcome=', answer, pointer]) {
    assert.ok(this.digest.includes(want), `digest: got ${JSON.stringify(this.digest)}, want it to contain ${want}`);
  }
});

Then('bound-child-summary-digest-size: the digest holds neither the prompts of the parent nor any intermediate turn', function () {
  for (const unwanted of ['PARENTPROMPT', 'PARENTFOLLOWUP', 'rework the catalog', 'INTERMEDIATE']) {
    assert.ok(!this.digest.includes(unwanted), `digest: got ${JSON.stringify(this.digest)}, want it without ${unwanted}`);
  }
});

Then('bound-child-summary-digest-size: the digest keeps {string} and the pointer {string}, and cuts no file pointer', function (start, pointer) {
  for (const want of [start, pointer]) {
    assert.ok(this.digest.includes(want), `digest: got ${JSON.stringify(this.digest)}, want it to contain ${want}`);
  }
  for (const listed of this.digest.match(/artifact:[^\s,]*/g) || []) {
    assert.ok(this.files.includes(listed.slice('artifact:'.length)), `file pointer: got ${listed}, want a whole one`);
  }
});
