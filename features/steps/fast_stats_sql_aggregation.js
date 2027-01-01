const { Given, When, Then, After, BeforeAll, AfterAll } = require('@cucumber/cucumber');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const { spawnSync } = require('node:child_process');
const { DatabaseSync } = require('node:sqlite');

const windowStart = 1700000000;

let buildDir;
let relBinary;

BeforeAll({ timeout: 600000 }, function () {
  buildDir = fs.mkdtempSync(path.join(os.tmpdir(), 'rel-sql-stats-bin-'));
  relBinary = path.join(buildDir, 'rel');
  const built = spawnSync('go', ['build', '-o', relBinary, './cmd/rel'], { encoding: 'utf8' });
  assert.equal(built.status, 0, built.stderr);
});

AfterAll(function () {
  fs.rmSync(buildDir, { recursive: true, force: true });
});

After(function () {
  if (this.sqlStats) fs.rmSync(this.sqlStats.root, { recursive: true, force: true });
});

function runRel(store, args) {
  const result = spawnSync(relBinary, ['--db', store.db, ...args], {
    cwd: store.root,
    env: { HOME: store.home, PATH: '/usr/bin:/bin' },
    encoding: 'utf8',
    timeout: 20000,
  });
  assert.equal(result.status, 0, `got rel ${args.join(' ')} ${result.stdout}${result.stderr}, want success`);
  return result.stdout;
}

function withDB(store, work) {
  const db = new DatabaseSync(store.db);
  try {
    return work(db);
  } finally {
    db.close();
  }
}

function newStore(world) {
  const root = fs.mkdtempSync(path.join(os.tmpdir(), 'rel-sql-stats-'));
  const store = { root, home: path.join(root, 'home'), db: path.join(root, 'rel.db') };
  world.sqlStats = store;
  fs.mkdirSync(store.home);
  runRel(store, ['sessions', 'list']);
  return store;
}

function seed(db) {
  const job = db.prepare(`
    INSERT INTO jobs (id, namespace, capability, command_json, cwd, status, tier,
      input_tokens, output_tokens, cost_usd, created_at, updated_at)
    VALUES (?, ?, 'shell', '[]', '/work', 'succeeded', ?, ?, ?, ?, ?, ?)`);
  for (const [id, namespace, tier, input, output, cost, createdAt] of [
    ['job-a', 'alpha', 'fast', 100, 20, 0.5, windowStart],
    ['job-b', 'alpha', 'fast', 10, null, null, windowStart + 1],
    ['job-c', 'beta', '', null, null, null, windowStart + 2],
    ['job-old', 'alpha', 'fast', 7000, 7000, 7, windowStart - 1],
  ]) {
    job.run(id, namespace, tier, input, output, cost, createdAt, createdAt);
  }
  const session = db.prepare(`
    INSERT INTO sessions (id, namespace, harness, job_id, compaction_count,
      usage_input_tokens, usage_output_tokens, cost_usd, created_at, updated_at)
    VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`);
  for (const [id, namespace, harness, jobId, compactions, input, output, cost, createdAt] of [
    ['sess-a', 'alpha', 'claude', 'job-a', 2, 1000, null, 0.25, windowStart],
    ['sess-b', 'beta', 'claude', '', 0, 1, 2, 0.125, windowStart + 1],
    ['sess-c', 'alpha', 'codex', 'job-c', 0, null, null, null, windowStart + 2],
    ['sess-old', 'alpha', 'claude', 'job-a', 9, 9000, 9000, 9, windowStart - 1],
  ]) {
    session.run(id, namespace, harness, jobId, compactions, input, output, cost, createdAt, createdAt);
  }
}

function reportStats(store, extra) {
  const since = new Date(windowStart * 1000).toISOString().replace('.000Z', 'Z');
  const out = runRel(store, ['--jsonl', 'stats', '--since', since, ...extra]);
  store.report = out.trim().split('\n').map((line) => JSON.parse(line));
}

Given('a rel database holding usage from several tiers, harnesses and namespaces', function () {
  withDB(newStore(this), seed);
});

Given('a rel database from the previous release with no creation-time index on jobs', function () {
  withDB(newStore(this), (db) => {
    const createdIndexes = db.prepare(`
      SELECT l.name FROM pragma_index_list('jobs') l, pragma_index_info(l.name) i
      WHERE i.seqno = 0 AND i.name = 'created_at'`).all();
    for (const { name } of createdIndexes) db.exec(`DROP INDEX "${name}"`);
    db.exec('PRAGMA user_version = 1');
    seed(db);
  });
});

When('I report stats as jsonl since the start of the window', function () {
  reportStats(this.sqlStats, []);
});

When('I report stats as jsonl since the start of the window for harness {string}', function (harness) {
  reportStats(this.sqlStats, ['--harness', harness]);
});

Then('the stats summary counts {int} sessions, {int} jobs and {int} compactions', function (sessions, jobs, compactions) {
  const [summary] = this.sqlStats.report;
  assert.deepEqual(
    { sessions: summary.sessions, jobs: summary.jobs, compactions: summary.compactions },
    { sessions, jobs, compactions },
  );
});

Then('the stats summary totals {int} input tokens, {int} output tokens and {float} dollars', function (input, output, cost) {
  const [summary] = this.sqlStats.report;
  assert.deepEqual(summary.usage, { input_tokens: input, output_tokens: output, cost_usd: cost });
});

Then('the stats breakdowns are:', function (table) {
  const expected = table.hashes().map((row) => {
    const usage = {};
    for (const [column, field] of [['input', 'input_tokens'], ['output', 'output_tokens'], ['cost', 'cost_usd']]) {
      if (row[column] !== 'omit') usage[field] = Number(row[column]);
    }
    return { type: row.type, key: row.key, sessions: Number(row.sessions), jobs: Number(row.jobs), usage };
  });
  assert.deepEqual(this.sqlStats.report.slice(1), expected);
});

Then('a creation-time window over jobs is searched through an index', function () {
  const plan = withDB(this.sqlStats, (db) => db
    .prepare('EXPLAIN QUERY PLAN SELECT id FROM jobs WHERE created_at >= 1 AND created_at <= 2')
    .all()
    .map((row) => row.detail)
    .join('\n'));
  assert.match(plan, /SEARCH jobs USING (COVERING )?INDEX \S+ \(created_at>/, `got plan ${plan}, want an index search`);
});
