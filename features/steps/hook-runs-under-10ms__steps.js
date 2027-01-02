const { Given, When, Then, After, AfterAll } = require('@cucumber/cucumber');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const { spawnSync } = require('node:child_process');
const { randomUUID } = require('node:crypto');
const { DatabaseSync } = require('node:sqlite');

const standingRequest = 'please always run the tests before you finish';
let releaseBuild;

function buildRelease() {
  if (releaseBuild) return releaseBuild;
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'rel-hook-speed-bin-'));
  const binary = path.join(dir, 'rel');
  const built = spawnSync('go', ['build', '-trimpath', '-ldflags', '-s -w', '-o', binary, './cmd/rel'], {
    env: { ...process.env, CGO_ENABLED: '0' },
    encoding: 'utf8',
  });
  assert.equal(built.status, 0, built.stderr);
  releaseBuild = { dir, binary };
  return releaseBuild;
}

AfterAll(function () {
  if (releaseBuild) fs.rmSync(releaseBuild.dir, { recursive: true, force: true });
});

After(function () {
  if (this.hookSpeed) fs.rmSync(this.hookSpeed.root, { recursive: true, force: true });
});

function rel(world, args, input, role) {
  const env = { HOME: world.root, PATH: '/usr/bin:/bin' };
  if (role) env.RELAJO_ROLE = role;
  const started = process.hrtime.bigint();
  const result = spawnSync(world.binary, ['--db', world.db, ...args], { cwd: world.root, env, input, encoding: 'utf8', timeout: 60000 });
  const milliseconds = Number(process.hrtime.bigint() - started) / 1e6;
  assert.equal(result.status, 0, `got exit ${result.status} from rel ${args.join(' ')}: ${result.stdout}${result.stderr}, want 0`);
  return { milliseconds, stdout: result.stdout };
}

function hook(world, event) {
  const payload = {
    session_id: world.session,
    cwd: world.root,
    transcript_path: world.transcript,
    tool_name: 'Bash',
    tool_input: { command: 'ls # direct' },
    tool_response: 'ok',
    prompt: 'continue',
  };
  return rel(world, ['hook', 'run', event], JSON.stringify(payload), world.role);
}

function line(entry) {
  return `${JSON.stringify({ entrypoint: 'cli', timestamp: new Date().toISOString(), ...entry })}\n`;
}

function compaction() {
  return line({ type: 'system', subtype: 'compact_boundary' });
}

function writeTranscript(file, megabytes) {
  const output = 'output of the tool call '.repeat(80);
  const chunks = [line({ type: 'user', message: { role: 'user', content: standingRequest } }), compaction()];
  let size = 0;
  for (let i = 0; size < megabytes * 1024 * 1024; i++) {
    const call = line({ type: 'assistant', message: { role: 'assistant', content: [{ type: 'tool_use', id: `t${i}`, name: 'Bash', input: { command: 'ls' } }] } });
    const result = line({ type: 'user', message: { role: 'user', content: [{ type: 'tool_result', tool_use_id: `t${i}`, content: output }] } });
    chunks.push(call, result);
    size += call.length + result.length;
  }
  fs.writeFileSync(file, chunks.join(''));
}

Given('hook-runs-under-10ms: a release build of rel', { timeout: 600000 }, function () {
  const root = fs.mkdtempSync(path.join(os.tmpdir(), 'rel-hook-speed-'));
  this.hookSpeed = { root, db: path.join(root, 'rel.db'), binary: buildRelease().binary };
});

Given('hook-runs-under-10ms: a database with {int} recorded sessions', { timeout: 120000 }, function (total) {
  const world = this.hookSpeed;
  rel(world, ['sessions', 'list']);
  const text = 'fix the flaky test in the runner package and report the result '.repeat(8);
  const db = new DatabaseSync(world.db);
  try {
    const insert = db.prepare(`
      INSERT INTO sessions (id, harness, host, cwd, first_prompt, summary, created_at, updated_at)
      VALUES (?, 'claude', 'local', '/work/seed', ?, ?, 1700000000, 1700000000)
    `);
    db.exec('BEGIN');
    for (let i = 0; i < total; i++) insert.run(randomUUID(), text, text);
    db.exec(`
      INSERT INTO sessions_fts (id, harness, host, cwd, kind, outcome, first_prompt, summary, pointers, family, model)
      SELECT id, harness, host, cwd, kind, outcome, first_prompt, summary, '', family, model FROM sessions
    `);
    db.exec('COMMIT');
  } finally {
    db.close();
  }
});

Given(/^hook-runs-under-10ms: an? (worker|interactive) session with a (\d+) MB transcript$/, { timeout: 120000 }, function (kind, megabytes) {
  const world = this.hookSpeed;
  world.session = `${kind}-session`;
  world.role = kind === 'worker' ? 'worker' : 'orchestrator';
  world.transcript = path.join(world.root, 'transcript.jsonl');
  writeTranscript(world.transcript, Number(megabytes));
  hook(world, 'user-prompt-submit');
});

Then('hook-runs-under-10ms: the median of {int} warm {string} hooks is at most {int} ms', { timeout: 120000 }, function (runs, event, limit) {
  const world = this.hookSpeed;
  hook(world, event);
  const times = Array.from({ length: runs }, () => hook(world, event).milliseconds).sort((a, b) => a - b);
  const median = times[Math.floor(runs / 2)];
  assert.ok(median <= limit, `got a median of ${median.toFixed(1)} ms for ${event} (${times.map((t) => t.toFixed(1)).join(', ')}), want at most ${limit} ms`);
});

Given('hook-runs-under-10ms: the session has submitted prompts until no reminder is due', { timeout: 120000 }, function () {
  const world = this.hookSpeed;
  hook(world, 'user-prompt-submit');
  const { stdout } = hook(world, 'user-prompt-submit');
  assert.ok(!stdout.includes(standingRequest), `got ${stdout}, want no reminder`);
});

When('hook-runs-under-10ms: a further compaction is added to the transcript', function () {
  fs.appendFileSync(this.hookSpeed.transcript, compaction());
});

Then('hook-runs-under-10ms: the next prompt delivers the compaction reminder', { timeout: 60000 }, function () {
  const { stdout } = hook(this.hookSpeed, 'user-prompt-submit');
  assert.ok(stdout.includes(standingRequest), `got ${JSON.stringify(stdout)}, want the reminder with ${JSON.stringify(standingRequest)}`);
});

Then('hook-runs-under-10ms: the prompt after that delivers no reminder', { timeout: 60000 }, function () {
  const { stdout } = hook(this.hookSpeed, 'user-prompt-submit');
  assert.ok(!stdout.includes(standingRequest), `got ${stdout}, want no reminder`);
});
