const { Given, When, Then, After } = require('@cucumber/cucumber');
const assert = require('node:assert/strict');
const { spawn, spawnSync } = require('node:child_process');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const readline = require('node:readline');
const { DatabaseSync } = require('node:sqlite');

const P = 'bound-cli-and-mcp-response-bytes:';

function run(world, args) {
  const result = spawnSync(world.bin, args, { cwd: world.root, env: world.env, encoding: 'utf8', timeout: 30000, maxBuffer: 64 * 1024 * 1024 });
  assert.equal(result.status, 0, `rel ${args.join(' ')}: ${result.error ?? ''}${result.stdout}${result.stderr}`);
  return { stdout: result.stdout, stderr: result.stderr };
}

function fits(name, text, limit) {
  const size = Buffer.byteLength(text, 'utf8');
  assert.ok(size <= limit, `${name}: got ${size} bytes, want at most ${limit}`);
}

function records(jsonl) {
  return jsonl.trim().split('\n').map((line) => JSON.parse(line));
}

function jobID(i) {
  return `bound-job-${String(i).padStart(3, '0')}`;
}

function sessionID(i) {
  return `bound-sess-${String(i).padStart(3, '0')}`;
}

function rows(text, prefix) {
  return text.split('\n').filter((line) => line.startsWith(prefix));
}

function world(self) {
  const root = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), 'rel-cap-')));
  const home = path.join(root, 'home');
  const db = path.join(root, 'relajo.db');
  fs.mkdirSync(path.join(home, '.config', 'relajo'), { recursive: true });
  let config = `db = "${db}"\n`;
  for (let i = 0; i < 12; i++) {
    config += `[tiers.tier-${String(i).padStart(2, '0')}]\nharness = "claude"\nmodel = "stub-model"\ndescription = "${'d'.repeat(600)}"\n`;
  }
  fs.writeFileSync(path.join(home, '.config', 'relajo', 'config.toml'), config);
  const bin = path.join(root, 'rel');
  const built = spawnSync('go', ['build', '-o', bin, './cmd/rel'], { encoding: 'utf8' });
  assert.equal(built.status, 0, built.stderr);
  self.capWorld = { root, db, bin, env: { HOME: home, PATH: '/usr/bin:/bin' } };
  run(self.capWorld, ['capability', 'add', 'claude', '--max', '4']);
  return self.capWorld;
}

function seed(w, fill) {
  const database = new DatabaseSync(w.db);
  try {
    database.exec('PRAGMA busy_timeout = 10000');
    database.exec('BEGIN');
    fill(database, Math.floor(Date.now() / 1000));
    database.exec('COMMIT');
  } finally {
    database.close();
  }
}

After(function () {
  if (this.capWorld) fs.rmSync(this.capWorld.root, { recursive: true, force: true });
});

Given(`${P} a store with {int} running jobs and {int} indexed sessions`, { timeout: 110000 }, function (jobs, sessions) {
  const w = world(this);
  seed(w, (database, now) => {
    const job = database.prepare(`INSERT INTO jobs (id, capability, command_json, cwd, status, tier, result, created_at, updated_at)
      VALUES (?, 'claude', '["true"]', ?, 'running', 'tier-00', ?, ?, ?)`);
    for (let i = 0; i < jobs; i++) {
      job.run(jobID(i), `/work/${'c'.repeat(80)}`, 'r'.repeat(900), now - i, now - i);
    }
    const session = database.prepare(`INSERT INTO sessions (id, harness, state, cwd, summary, first_prompt, started_at, last_entry_at, last_activity_at, created_at, updated_at)
      VALUES (?, 'claude', 'idle', ?, ?, ?, ?, ?, ?, ?, ?)`);
    const index = database.prepare('INSERT INTO sessions_fts (id, summary, first_prompt) VALUES (?, ?, ?)');
    const text = `needle ${'s'.repeat(900)}`;
    for (let i = 0; i < sessions; i++) {
      const at = now - 86400 * 3 - i;
      session.run(sessionID(i), `/work/${'c'.repeat(160)}`, text, text, at, at, at, at, at);
      index.run(sessionID(i), text, text);
    }
  });
});

When(`${P} I run the fleet command in its text, JSONL and JSON forms`, function () {
  const w = this.capWorld;
  w.text = run(w, ['fleet']).stdout;
  w.jsonl = run(w, ['fleet', '--jsonl']).stdout;
  w.json = run(w, ['fleet', '--json']).stdout;
});

Then(`${P} every fleet form is at most {int} bytes`, function (limit) {
  const w = this.capWorld;
  fits('fleet', w.text, limit);
  fits('fleet --jsonl', w.jsonl, limit);
  fits('fleet --json', w.json, limit);
});

Then(`${P} the fleet summary keeps the local host, all {int} tier names and a running job, and points to --full`, function (tiers) {
  const w = this.capWorld;
  assert.match(w.text, /^hosts:\n {2}\S+ local reachable/);
  for (let i = 0; i < tiers; i++) {
    assert.ok(w.text.includes(`tier-${String(i).padStart(2, '0')}`), `text lacks tier ${i}: ${w.text}`);
  }
  assert.match(w.text, /job bound-job-\d+/);
  assert.match(w.text, /--full/);
  const lines = records(w.jsonl);
  assert.equal(lines[0].type, 'host');
  assert.ok(lines.some((record) => record.type === 'job'), w.jsonl);
  assert.ok(lines.some((record) => record.type === 'truncated'), w.jsonl);
  const object = JSON.parse(w.json);
  assert.ok(object.omitted_nodes > 0, w.json);
});

Then(`${P} fleet with --full still lists all {int} jobs with whole tier descriptions`, function (jobs) {
  const out = run(this.capWorld, ['fleet', '--full']).stdout;
  assert.equal((out.match(/^\s+job bound-job-\d+/gm) ?? []).length, jobs);
  assert.ok(out.includes('d'.repeat(600)), 'a tier description was shortened');
  assert.ok(!out.includes('truncated:'), out.slice(-300));
});

When(`${P} I run the job list command in its text, JSONL and JSON forms`, function () {
  const w = this.capWorld;
  w.text = run(w, ['job', 'list']).stdout;
  w.jsonl = run(w, ['--jsonl', 'job', 'list']).stdout;
  const json = run(w, ['job', 'list', '--json']);
  w.json = json.stdout;
  w.jsonNotice = json.stderr;
});

Then(`${P} every job list form is at most {int} bytes`, function (limit) {
  const w = this.capWorld;
  fits('job list', w.text, limit);
  fits('job list --jsonl', w.jsonl, limit);
  fits('job list --json', w.json, limit);
});

Then(`${P} every job list form shows the newest jobs and says how many of {int} it shows`, function (total) {
  const w = this.capWorld;
  const check = (name, ids, notice) => {
    assert.ok(ids.length > 0, `${name} shows no job`);
    assert.deepEqual(ids, ids.map((_, i) => jobID(i)), name);
    assert.ok(notice.includes(`showing ${ids.length} of ${total} jobs`), `${name}: ${notice}`);
    assert.match(notice, /--full/);
  };
  check('job list', rows(w.text, 'bound-job-').map((line) => line.split(':')[0]), w.text);
  check('job list --jsonl', records(w.jsonl).filter((r) => r.level === 'note').map((r) => r.path), w.jsonl);
  check('job list --json', JSON.parse(w.json).map((entry) => entry.id), w.jsonNotice);
});

Then(`${P} job list with --limit 0 or --full still returns all {int} jobs`, function (total) {
  const w = this.capWorld;
  const remote = records(run(w, ['--jsonl', 'job', 'list', '--limit', '0']).stdout).filter((r) => r.level === 'note');
  assert.equal(remote.length, total, '--limit 0');
  const full = run(w, ['job', 'list', '--full']).stdout;
  assert.equal(rows(full, 'bound-job-').length, total, '--full');
  assert.ok(full.includes('r'.repeat(900)), '--full shortened a result');
});

When(`${P} I search the sessions in text and JSONL forms`, function () {
  const w = this.capWorld;
  w.text = run(w, ['sessions', 'find', 'needle']).stdout;
  w.jsonl = run(w, ['--jsonl', 'sessions', 'find', 'needle']).stdout;
});

Then(`${P} both search forms are at most {int} bytes`, function (limit) {
  const w = this.capWorld;
  fits('sessions find', w.text, limit);
  fits('sessions find --jsonl', w.jsonl, limit);
});

Then(`${P} both search forms say how many of {int} sessions they show`, function (total) {
  const w = this.capWorld;
  for (const [name, out, shown] of [
    ['text', w.text, rows(w.text, 'bound-sess-').length],
    ['jsonl', w.jsonl, records(w.jsonl).filter((r) => r.level === 'note').length],
  ]) {
    assert.ok(shown > 0, `${name} shows no session`);
    assert.ok(out.includes(`showing ${shown} of ${total} sessions`), `${name}: ${out}`);
    assert.match(out, /--full/);
  }
});

Then(`${P} search with --limit {int} or --full still returns that many or all {int} sessions`, function (limit, total) {
  const w = this.capWorld;
  assert.equal(rows(run(w, ['sessions', 'find', 'needle', '--limit', String(limit)]).stdout, 'bound-sess-').length, limit);
  const full = run(w, ['sessions', 'find', 'needle', '--full']).stdout;
  assert.equal(rows(full, 'bound-sess-').length, total);
  assert.ok(full.includes('s'.repeat(900)), '--full shortened a snippet');
});

When(`${P} an MCP client asks for the fleet, job status, recent sessions and a session search`, { timeout: 60000 }, async function () {
  const w = this.capWorld;
  const server = spawn(w.bin, ['mcp'], { cwd: w.root, env: w.env, stdio: ['pipe', 'pipe', 'pipe'] });
  const lines = readline.createInterface({ input: server.stdout })[Symbol.asyncIterator]();
  let next = 0;
  const request = async (method, params) => {
    const id = ++next;
    server.stdin.write(`${JSON.stringify({ jsonrpc: '2.0', id, method, params })}\n`);
    for (;;) {
      const line = await lines.next();
      assert.ok(!line.done, `rel mcp closed before answering ${method}`);
      const message = JSON.parse(line.value);
      if (message.id === id) return message;
    }
  };
  try {
    await request('initialize', { protocolVersion: '2024-11-05', capabilities: {}, clientInfo: { name: 'check', version: '1' } });
    const call = async (name, args) => {
      const answer = await request('tools/call', { name, arguments: args });
      assert.ok(answer.result && !answer.result.isError, JSON.stringify(answer));
      return answer.result.content.map((part) => part.text).join('');
    };
    w.mcp = {
      fleet: await call('relajo_fleet', {}),
      status: await call('relajo_status', {}),
      recent: await call('relajo_sessions', {}),
      search: await call('relajo_sessions', { query: 'needle' }),
      limited: await call('relajo_sessions', { limit: 20 }),
    };
  } finally {
    server.kill();
  }
});

Then(`${P} each default MCP list answer is at most {int} bytes`, function (limit) {
  const { fleet, status, recent, search } = this.capWorld.mcp;
  fits('relajo_fleet', fleet, limit);
  fits('relajo_status', status, limit);
  fits('relajo_sessions', recent, limit);
  fits('relajo_sessions query', search, limit);
});

Then(`${P} each shortened MCP list says how many entries it shows`, function () {
  const { status, recent, search } = this.capWorld.mcp;
  for (const [name, out, prefix, noun] of [
    ['relajo_status', status, 'job=bound-job-', 'jobs'],
    ['relajo_sessions', recent, 'bound-sess-', 'sessions'],
    ['relajo_sessions query', search, 'bound-sess-', 'sessions'],
  ]) {
    const shown = rows(out, prefix).length;
    assert.ok(shown > 0, `${name} shows nothing: ${out}`);
    assert.match(out, new RegExp(`showing ${shown} of \\d+ ${noun}`), `${name}: ${out}`);
  }
});

Then(`${P} relajo_sessions with an explicit limit of {int} still returns {int} sessions`, function (limit, count) {
  assert.equal(limit, 20);
  assert.equal(rows(this.capWorld.mcp.limited, 'bound-sess-').length, count);
});
