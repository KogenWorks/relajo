const { Given, When, Then, After } = require('@cucumber/cucumber');
const assert = require('assert');
const fs = require('fs');
const os = require('os');
const path = require('path');
const { execFileSync } = require('child_process');

const prefix = 'only-notify-parent-on-child-finish:';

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
  world.dir = fs.mkdtempSync(path.join(os.tmpdir(), 'child-finish-'));
  world.bin = path.join(world.dir, 'rel');
  world.db = path.join(world.dir, 'rel.db');
  world.transcript = path.join(world.dir, 'child.jsonl');
  execFileSync('go', ['build', '-o', world.bin, './cmd/rel'], {
    env: { ...process.env, CGO_ENABLED: '0' },
    timeout: 110000,
  });
  const lines = [
    say('user', 'rework the catalog'),
    say('assistant', 'started on the catalog'),
    say('user', 'continue'),
    say('assistant', 'made commit 1a2b3c4d5e'),
  ];
  fs.writeFileSync(world.transcript, lines.join('\n') + '\n');
}

function row(extra) {
  return JSON.stringify([{ id: 'child-1', harness: 'claude', parent_session_id: 'parent-1', ...extra }]);
}

function quote(text) {
  return `'${text.replaceAll("'", `'\\''`)}'`;
}

function reports(listing) {
  return listing
    .split('\n')
    .filter(Boolean)
    .map((line) => JSON.parse(line).message)
    .filter((message) => message && message.startsWith('sender=child-1 '));
}

function parentListing(world) {
  return rel(world, ['--jsonl', 'message', 'list', '--full', '--session', 'parent-1']);
}

function summarize(world, times) {
  const outputs = [];
  for (let i = 0; i < times; i++) {
    outputs.push(rel(world, ['sessions', 'summarize', 'child-1', '--trigger', i === 0 ? 'manual' : 'exit']));
  }
  return outputs;
}

function assertOneReport(listing) {
  const found = reports(listing);
  assert.strictEqual(found.length, 1, `child_summary messages to the parent: got ${found.length}, want 1:\n${found.join('\n')}`);
  return found[0];
}

function assertStillRunning(outputs) {
  assert.ok(outputs.length > 0, 'passes while running: got 0, want at least 1');
  for (const output of outputs) {
    assert.ok(output.includes('outcome=running'), `pass while the child runs: got ${JSON.stringify(output)}, want outcome=running`);
  }
}

After(function () {
  if (this.dir) fs.rmSync(this.dir, { recursive: true, force: true });
});

Given(`${prefix} a child job whose session is summarized {int} times while it runs and which exits with code {int}`, { timeout: 120000 }, function (times, code) {
  setUp(this);
  this.times = times;
  const cli = `${quote(this.bin)} --db ${quote(this.db)}`;
  const out = (name) => quote(path.join(this.dir, name));
  const script = [
    'set -e',
    `${cli} sessions add ${quote(this.transcript)} --harness claude --id child-1 --job "$RELAJO_JOB"`,
    `printf '%s' ${quote(row({ runtime_state: 'idle' }))} | ${cli} sessions import`,
  ];
  for (let i = 1; i <= times; i++) {
    if (i === times) {
      script.push(`printf '%s' ${quote(row({ exited_at: 1700000000 }))} | ${cli} sessions import`);
    }
    script.push(`printf '%s\\n' ${quote(say('assistant', `step ${i} done`))} >> ${quote(this.transcript)}`);
    script.push(`${cli} sessions summarize child-1 --trigger ${i === times ? 'exit' : 'manual'} > ${out(`pass-${i}`)}`);
  }
  script.push(`${cli} --jsonl message list --full --session parent-1 > ${out('during.jsonl')}`);
  script.push(`exit ${code}`);
  const file = path.join(this.dir, 'job.sh');
  fs.writeFileSync(file, script.join('\n') + '\n');
  rel(this, ['capability', 'add', 'work', '--max', '1']);
  this.job = rel(this, ['job', 'add', '--capability', 'work', '--parent', 'parent-1', '--cwd', this.dir, '--', '/bin/sh', file]).trim();
});

When(`${prefix} the job runs to its end`, { timeout: 120000 }, function () {
  rel(this, ['job', 'run', this.job]);
});

Then(`${prefix} the parent had no child_summary while the job was running`, function () {
  const during = path.join(this.dir, 'during.jsonl');
  assert.ok(fs.existsSync(during), `job script: got no listing at ${during}, want one`);
  const found = reports(fs.readFileSync(during, 'utf8'));
  assert.strictEqual(found.length, 0, `child_summary messages while the job runs: got ${found.length}, want 0:\n${found.join('\n')}`);
});

Then(`${prefix} no pass while the job was running marked the child accomplished`, function () {
  assertStillRunning(Array.from({ length: this.times }, (_, i) => fs.readFileSync(path.join(this.dir, `pass-${i + 1}`), 'utf8')));
});

Then(`${prefix} the parent has exactly one child_summary`, function () {
  assertOneReport(parentListing(this));
});

Then(`${prefix} the parent has exactly one child_summary with outcome=accomplished`, function () {
  const report = assertOneReport(parentListing(this));
  assert.ok(report.includes('outcome=accomplished'), `child_summary: got ${report}, want outcome=accomplished`);
});

Then(`${prefix} after {int} more summarizer passes the parent still has exactly one child_summary`, function (times) {
  summarize(this, times);
  assertOneReport(parentListing(this));
});

Given(`${prefix} an idle child session that has no job and has not exited`, { timeout: 120000 }, function () {
  setUp(this);
  rel(this, ['sessions', 'add', this.transcript, '--harness', 'claude', '--id', 'child-1']);
  rel(this, ['sessions', 'import'], row({ runtime_state: 'idle' }));
});

When(`${prefix} it is summarized {int} times`, function (times) {
  this.outputs = summarize(this, times);
});

Then(`${prefix} the parent has no child_summary and the child is not marked accomplished`, function () {
  const found = reports(parentListing(this));
  assert.strictEqual(found.length, 0, `child_summary messages before the exit: got ${found.length}, want 0:\n${found.join('\n')}`);
  assertStillRunning(this.outputs);
});

When(`${prefix} the child session exits and is summarized {int} times`, function (times) {
  rel(this, ['sessions', 'import'], row({ exited_at: 1700000000, runtime_state: 'ended' }));
  summarize(this, times);
});
