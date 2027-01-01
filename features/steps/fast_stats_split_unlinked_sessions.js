const { Given, When, Then, After, BeforeAll, AfterAll } = require('@cucumber/cucumber');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const { spawnSync } = require('node:child_process');
const { DatabaseSync } = require('node:sqlite');

let buildDir;
let relBinary;

BeforeAll({ timeout: 600000 }, function () {
  buildDir = fs.mkdtempSync(path.join(os.tmpdir(), 'rel-split-stats-bin-'));
  relBinary = path.join(buildDir, 'rel');
  const built = spawnSync('go', ['build', '-o', relBinary, './cmd/rel'], { encoding: 'utf8' });
  assert.equal(built.status, 0, built.stderr);
});

AfterAll(function () {
  fs.rmSync(buildDir, { recursive: true, force: true });
});

After(function () {
  if (this.splitStats) fs.rmSync(this.splitStats.root, { recursive: true, force: true });
});

function runRel(history, args) {
  const result = spawnSync(relBinary, ['--db', history.db, ...args], {
    cwd: history.root,
    env: { HOME: history.home, PATH: '/usr/bin:/bin' },
    encoding: 'utf8',
    timeout: 20000,
  });
  assert.equal(result.status, 0, `got rel ${args.join(' ')} ${result.stdout}${result.stderr}, want success`);
  return result.stdout;
}

function withDB(history, work) {
  const db = new DatabaseSync(history.db);
  try {
    work(db);
  } finally {
    db.close();
  }
}

function insertJob(db, [id, namespace, tier, input, output, cost, createdAt]) {
  db.prepare(`
    INSERT INTO jobs (id, namespace, capability, command_json, cwd, status, tier,
      input_tokens, output_tokens, cost_usd, created_at, updated_at)
    VALUES (?, ?, 'shell', '[]', '/work', 'succeeded', ?, ?, ?, ?, ?, ?)`)
    .run(id, namespace, tier, input, output, cost, createdAt, createdAt);
}

Given('a rel history with job-linked and unlinked sessions', function () {
  const root = fs.mkdtempSync(path.join(os.tmpdir(), 'rel-split-stats-'));
  this.splitStats = { root, home: path.join(root, 'home'), db: path.join(root, 'rel.db') };
  fs.mkdirSync(this.splitStats.home);
  runRel(this.splitStats, ['sessions', 'list']);

  const now = Math.floor(Date.now() / 1000);
  const recent = now - 3600;
  const earlier = now - 3 * 3600;
  const expired = now - 40 * 86400;
  withDB(this.splitStats, (db) => {
    insertJob(db, ['job-fast', 'alpha', 'fast', 100, 20, 0.5, recent]);
    insertJob(db, ['job-slow', 'beta', 'slow', 10, null, 0.25, earlier]);
    const session = db.prepare(`
      INSERT INTO sessions (id, namespace, harness, job_id, compaction_count,
        usage_input_tokens, usage_output_tokens, cost_usd, created_at, updated_at)
      VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`);
    for (const [id, namespace, harness, jobId, compactions, input, output, cost, createdAt] of [
      ['linked-fast', 'alpha', 'claude', 'job-fast', 2, 1000, 5, 0.25, recent],
      ['linked-slow', 'beta', 'codex', 'job-slow', 1, 200, 7, 0.125, earlier],
      ['linked-gone', 'alpha', 'claude', 'job-gone', 0, 3, 1, null, recent],
      ['free-claude', 'alpha', 'claude', '', 1, 40, 2, 0.5, recent],
      ['free-codex', 'beta', 'codex', '', 0, 5, null, null, earlier],
      ['free-expired', 'alpha', 'claude', '', 9, 9000, 9000, 9, expired],
    ]) {
      session.run(id, namespace, harness, jobId, compactions, input, output, cost, createdAt, createdAt);
    }
  });
});

Given('the history also holds a job with an empty id and tier {string}', function (tier) {
  withDB(this.splitStats, (db) => {
    insertJob(db, ['', 'alpha', tier, null, null, null, Math.floor(Date.now() / 1000) - 3600]);
  });
});

When('I ask for split stats with {string}', function (filters) {
  const out = runRel(this.splitStats, ['--jsonl', 'stats', ...filters.split(' ').filter(Boolean)]);
  this.splitStats.report = out.trim().split('\n').map((line) => JSON.parse(line));
});

Then('split stats count {int} sessions, {int} jobs and {int} compactions', function (sessions, jobs, compactions) {
  const [summary] = this.splitStats.report;
  assert.deepEqual(
    { sessions: summary.sessions, jobs: summary.jobs, compactions: summary.compactions },
    { sessions, jobs, compactions },
  );
});

Then('split stats total {int} input tokens, {int} output tokens and {float} dollars', function (input, output, cost) {
  const [summary] = this.splitStats.report;
  assert.deepEqual(summary.usage, { input_tokens: input, output_tokens: output, cost_usd: cost });
});

Then('split stats break down as:', function (table) {
  const expected = table.hashes().map((row) => ({
    type: row.type,
    key: row.key,
    sessions: Number(row.sessions),
    jobs: Number(row.jobs),
    usage: { input_tokens: Number(row.input), output_tokens: Number(row.output), cost_usd: Number(row.cost) },
  }));
  assert.deepEqual(this.splitStats.report.slice(1), expected);
});
