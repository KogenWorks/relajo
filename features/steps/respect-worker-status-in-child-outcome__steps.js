const { Given, When, Then, After } = require('@cucumber/cucumber');
const assert = require('assert');
const fs = require('fs');
const os = require('os');
const path = require('path');
const { execFileSync } = require('child_process');

const prefix = 'respect-worker-status-in-child-outcome:';

function say(type, content) {
  const message = type === 'assistant' ? { content: [{ type: 'text', text: content }] } : { content };
  return JSON.stringify({ type, message });
}

function rel(world, args, input) {
  return execFileSync(world.bin, ['--db', world.db, ...args], {
    cwd: world.dir,
    env: { HOME: world.dir, PATH: '/usr/bin:/bin' },
    input,
    encoding: 'utf8',
    timeout: 60000,
  });
}

function setUp(world) {
  world.dir = fs.mkdtempSync(path.join(os.tmpdir(), 'worker-status-'));
  world.bin = path.join(world.dir, 'rel');
  world.db = path.join(world.dir, 'rel.db');
  execFileSync('go', ['build', '-o', world.bin, './cmd/rel'], {
    env: { ...process.env, CGO_ENABLED: '0' },
    timeout: 110000,
  });
}

function writeTranscript(world, id, lines) {
  const file = path.join(world.dir, `${id}.jsonl`);
  fs.writeFileSync(file, lines.join('\n') + '\n');
  return file;
}

function row(id, extra) {
  return JSON.stringify([{ id, harness: 'claude', parent_session_id: 'parent-1', ...extra }]);
}

function quote(text) {
  return `'${text.replaceAll("'", `'\\''`)}'`;
}

After(function () {
  if (this.dir) fs.rmSync(this.dir, { recursive: true, force: true, maxRetries: 5 });
});

Given(`${prefix} a one-prompt child job with check command {word} whose final output reports status {word}`, { timeout: 120000 }, function (check, status) {
  setUp(this);
  const transcript = writeTranscript(this, 'child-1', [
    say('user', 'rework the catalog'),
    say('assistant', `status: ${status}\nsummary: the catalog is not finished, see commit 1a2b3c4d5e`),
  ]);
  const cli = `${quote(this.bin)} --db ${quote(this.db)}`;
  const stop = JSON.stringify({ session_id: 'child-1', cwd: this.dir });
  const script = [
    'set -e',
    `${cli} sessions add ${quote(transcript)} --harness claude --id child-1 --job "$RELAJO_JOB"`,
    `printf '%s' ${quote(row('child-1', { runtime_state: 'idle' }))} | ${cli} sessions import`,
    `printf '%s' ${quote(stop)} | ${cli} hook run stop`,
    `${cli} sessions summarize child-1 --trigger exit`,
  ];
  const file = path.join(this.dir, 'job.sh');
  fs.writeFileSync(file, script.join('\n') + '\n');
  rel(this, ['capability', 'add', 'work', '--max', '1']);
  this.job = rel(this, ['job', 'add', '--capability', 'work', '--parent', 'parent-1', '--cwd', this.dir, '--check', check, '--', '/bin/sh', file]).trim();
});

When(`${prefix} the job runs to its end`, { timeout: 120000 }, function () {
  rel(this, ['job', 'run', this.job]);
});

Then(`${prefix} the parent has exactly one child_summary with outcome {word}`, function (outcome) {
  const listing = rel(this, ['--jsonl', 'message', 'list', '--full', '--session', 'parent-1']);
  const reports = listing
    .split('\n')
    .filter(Boolean)
    .map((line) => JSON.parse(line).message)
    .filter((message) => message && message.startsWith('sender=child-1 '));
  assert.strictEqual(reports.length, 1, `child_summary messages to the parent: got ${reports.length}, want 1:\n${listing}`);
  assert.ok(reports[0].includes(`outcome=${outcome},`), `child_summary: got ${reports[0]}, want outcome=${outcome}`);
});

Given(`${prefix} exited child sessions with these answers`, { timeout: 120000 }, function (table) {
  setUp(this);
  this.children = table.hashes();
  for (const child of this.children) {
    const transcript = writeTranscript(this, child.child, [
      say('user', 'rework the catalog'),
      say('assistant', child['earlier answer']),
      say('user', 'continue'),
      say('assistant', child['final answer']),
    ]);
    rel(this, ['sessions', 'add', transcript, '--harness', 'claude', '--id', child.child]);
    rel(this, ['sessions', 'import'], row(child.child, { exited_at: 1700000000, runtime_state: 'ended' }));
  }
});

When(`${prefix} each child is summarized`, function () {
  this.outputs = this.children.map((child) => rel(this, ['sessions', 'summarize', child.child]));
});

Then(`${prefix} each child has the outcome in the table`, function () {
  const got = this.children.map((child, i) => `${child.child}=${(this.outputs[i].match(/outcome=(\w+) /) || [])[1]}`);
  const want = this.children.map((child) => `${child.child}=${child.outcome}`);
  assert.deepStrictEqual(got, want, `child outcomes: got ${got.join(', ')}, want ${want.join(', ')}`);
});
