const { Given, When, Then, After, AfterAll } = require('@cucumber/cucumber');
const assert = require('node:assert/strict');
const { spawnSync } = require('node:child_process');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');

const P = 'count-antigravity-checkpoint-compactions:';
const SESSION = 'agy-checkpoint-session';

let buildDir;

function relBinary() {
  if (!buildDir) {
    const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'rel-agy-count-bin-'));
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

function transcriptRecords(messages, checkpoints) {
  const records = [];
  const add = (source, type, content) => records.push({
    step_index: records.length, source, type, status: 'DONE', created_at: '2026-01-01T00:00:00Z', content,
  });
  for (let turn = 0; turn < messages; turn += 1) {
    add('USER_EXPLICIT', 'USER_INPUT', `<USER_REQUEST>\nrequest ${turn}\n</USER_REQUEST>`);
    if (turn < checkpoints) add('SYSTEM', 'CHECKPOINT', `{{ CHECKPOINT ${turn} }}`);
    add('MODEL', 'PLANNER_RESPONSE', 'working');
    add('MODEL', 'PLANNER_RESPONSE', 'done');
  }
  return records;
}

function writeRecords(file, records) {
  fs.writeFileSync(file, records.map((record) => JSON.stringify(record) + '\n').join(''));
}

function hook(world, event) {
  rel(world, ['hook', 'run', event], JSON.stringify({
    conversationId: SESSION, transcriptPath: world.transcript, cwd: world.root,
  }));
}

function sessionRow(world) {
  const rows = JSON.parse(rel(world, ['sessions', 'list', '--json']));
  const row = rows.find((entry) => entry.id === SESSION);
  assert.ok(row, `got ${JSON.stringify(rows)}, want session ${SESSION}`);
  return row;
}

After(function () {
  if (this.agyCounts) fs.rmSync(this.agyCounts.root, { recursive: true, force: true, maxRetries: 5, retryDelay: 100 });
});

AfterAll(function () {
  if (buildDir) fs.rmSync(buildDir, { recursive: true, force: true });
});

Given(`${P} an Antigravity transcript with {int} user messages and {int} checkpoint(s)`, { timeout: 115000 }, function (messages, checkpoints) {
  const root = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), 'rel-agy-count-')));
  const logs = path.join(root, '.gemini', 'antigravity-cli', 'brain', SESSION, '.system_generated', 'logs');
  fs.mkdirSync(logs, { recursive: true });
  this.agyCounts = {
    root,
    rel: relBinary(),
    db: path.join(root, 'relajo.db'),
    env: { HOME: root, PATH: process.env.PATH },
    transcript: path.join(logs, 'transcript.jsonl'),
    records: transcriptRecords(messages, checkpoints),
  };
  writeRecords(this.agyCounts.transcript, this.agyCounts.records);
});

When(`${P} the sessions are scanned`, function () {
  rel(this.agyCounts, ['sessions', 'scan', '--home', this.agyCounts.root]);
});

When(`${P} the hooks run for every model invocation and turn end`, { timeout: 60000 }, function () {
  const { records, transcript } = this.agyCounts;
  records.forEach((record, index) => {
    writeRecords(transcript, records.slice(0, index + 1));
    if (record.source !== 'MODEL') return;
    hook(this.agyCounts, 'pre-invocation');
    if (record.content === 'done') hook(this.agyCounts, 'stop');
  });
});

Then(`${P} the session shows a compaction count of {int}`, function (want) {
  const got = sessionRow(this.agyCounts).compaction_count ?? 0;
  assert.equal(got, want, `got ${got}, want ${want}`);
});

Then(`${P} the session shows a turn count of {int}`, function (want) {
  const got = sessionRow(this.agyCounts).user_turn_count ?? 0;
  assert.equal(got, want, `got ${got}, want ${want}`);
});

Then(`${P} the stats show {int} compactions`, function (want) {
  const out = rel(this.agyCounts, ['stats', '--since', 'all']);
  assert.match(out, new RegExp(`^Compactions: ${want} `, 'm'), `got ${out}, want ${want} compactions`);
});
