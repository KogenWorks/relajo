const { Given, When, Then, After, BeforeAll, AfterAll } = require('@cucumber/cucumber');
const assert = require('node:assert/strict');
const { spawnSync } = require('node:child_process');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');

const maxBoundedBytes = 16 * 1024;
const longTailMarker = 'BOUND-FIND-TAIL-MARKER';

let buildDir;
let relBinary;

BeforeAll({ timeout: 600000 }, function () {
  buildDir = fs.mkdtempSync(path.join(os.tmpdir(), 'rel-bound-find-bin-'));
  relBinary = path.join(buildDir, 'rel');
  const built = spawnSync('go', ['build', '-o', relBinary, './cmd/rel'], { encoding: 'utf8' });
  assert.strictEqual(built.status, 0, built.stderr);
});

AfterAll(function () {
  if (buildDir) fs.rmSync(buildDir, { recursive: true, force: true });
});

After(function () {
  if (this.boundSessionsFind) {
    fs.rmSync(this.boundSessionsFind.root, { recursive: true, force: true });
  }
});

function runRel(world, args) {
  const result = spawnSync(relBinary, ['--db', world.db, ...args], {
    cwd: world.root,
    env: world.env,
    encoding: 'utf8',
    timeout: 30000,
    maxBuffer: 64 * 1024 * 1024,
  });
  assert.strictEqual(result.status, 0, `rel ${args.join(' ')}: ${result.error ?? ''}${result.stdout}${result.stderr}`);
  return result.stdout;
}

function rowCount(output) {
  return output.split('\n').filter((line) => line.includes(':0:0: note: ')).length;
}

Given('a sessions search workspace with {int} indexed sessions matching {string} and long prompts', function (count, query) {
  const root = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), 'rel-bound-find-')));
  const home = path.join(root, 'home');
  const db = path.join(root, 'relajo.db');
  const claudeDir = path.join(home, '.claude', 'projects', 'repo');
  fs.mkdirSync(claudeDir, { recursive: true });
  for (let i = 1; i <= count; i++) {
    const id = `bound-find-${String(i).padStart(2, '0')}`;
    const prompt = `Search ${query} task ${i} ` + 'x'.repeat(3200) + ` ${longTailMarker}-${i}`;
    const lines = [
      JSON.stringify({ type: 'user', timestamp: '2026-01-01T00:00:00Z', message: { content: prompt } }),
      JSON.stringify({ type: 'assistant', timestamp: '2026-01-01T00:00:05Z', message: { content: [{ type: 'text', text: `Handled ${query} ${i}` }] } }),
    ].join('\n') + '\n';
    fs.writeFileSync(path.join(claudeDir, `${id}.jsonl`), lines);
  }
  const world = {
    root,
    home,
    db,
    env: { HOME: home, PATH: '/usr/bin:/bin', RELAJO_DB: db },
    count,
    lastOutput: '',
  };
  this.boundSessionsFind = world;
  runRel(world, ['sessions', 'scan', '--home', home]);
});

When('I run rel sessions find {string} without flags', function (query) {
  const world = this.boundSessionsFind;
  world.lastOutput = runRel(world, ['sessions', 'find', query]);
});

When('I run rel sessions find {string} with --full', function (query) {
  const world = this.boundSessionsFind;
  world.lastOutput = runRel(world, ['sessions', 'find', query, '--full']);
});

Then('the sessions find output has {int} rows, bounded snippets under {int} bytes total, and warns that more sessions exist', function (shown, byteLimit) {
  const world = this.boundSessionsFind;
  const rows = rowCount(world.lastOutput);
  assert.strictEqual(rows, shown, `got ${rows} rows, want ${shown}`);
  const bytes = Buffer.byteLength(world.lastOutput, 'utf8');
  assert.strictEqual(byteLimit, maxBoundedBytes);
  assert.ok(bytes < byteLimit, `got ${bytes} bytes, want < ${byteLimit}`);
  assert.ok(!world.lastOutput.includes(longTailMarker), 'expected long prompt tail to be truncated');
  assert.ok(world.lastOutput.includes('first_prompt_truncated=true'), `got ${world.lastOutput}, want first_prompt_truncated=true`);
  assert.ok(world.lastOutput.includes(`showing ${shown} of ${world.count} sessions`), `got ${world.lastOutput}, want truncation warning`);
});

Then('the sessions find output has all {int} rows with untruncated prompts and no truncation warning', function (expected) {
  const world = this.boundSessionsFind;
  const rows = rowCount(world.lastOutput);
  assert.strictEqual(rows, expected, `got ${rows} rows, want ${expected}`);
  assert.ok(!world.lastOutput.includes('truncated:0:0: warning:'), `unexpected truncation warning in output`);
  assert.ok(!world.lastOutput.includes('first_prompt_truncated=true'), `unexpected snippet truncation marker in --full output`);
  for (let i = 1; i <= expected; i++) {
    assert.ok(world.lastOutput.includes(`${longTailMarker}-${i}`), `missing full prompt tail for session ${i}`);
  }
});
