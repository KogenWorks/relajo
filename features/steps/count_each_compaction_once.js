const { Given, When, Then, After, AfterAll } = require('@cucumber/cucumber');
const assert = require('node:assert/strict');
const { spawnSync } = require('node:child_process');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');

const P = 'count-each-compaction-once:';
const SESSION = 'compaction-session-1';

let buildDir;

function relBinary() {
  if (!buildDir) {
    const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'rel-compaction-bin-'));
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

function hook(world, subcommand, fields) {
  rel(world, ['hook', 'run', subcommand], JSON.stringify({ session_id: SESSION, cwd: world.root, ...fields }));
}

After(function () {
  if (this.compactionOnce) fs.rmSync(this.compactionOnce.root, { recursive: true, force: true, maxRetries: 5, retryDelay: 100 });
});

AfterAll(function () {
  if (buildDir) fs.rmSync(buildDir, { recursive: true, force: true });
});

Given(`${P} a Claude Code session`, { timeout: 115000 }, function () {
  const root = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), 'rel-compaction-')));
  this.compactionOnce = {
    root,
    rel: relBinary(),
    db: path.join(root, 'relajo.db'),
    env: { HOME: root, PATH: process.env.PATH },
  };
  hook(this.compactionOnce, 'user-prompt-submit', { hook_event_name: 'UserPromptSubmit', prompt: 'start the work' });
});

When(`${P} a compaction runs and its pre-compaction event arrives {int} times`, function (times) {
  for (let i = 0; i < times; i += 1) {
    hook(this.compactionOnce, 'pre-compact', { hook_event_name: 'PreCompact', trigger: 'manual' });
  }
  hook(this.compactionOnce, 'post-compact', { hook_event_name: 'SessionStart', source: 'compact' });
});

Then(`${P} the session shows a compaction count of {int}`, function (want) {
  const rows = JSON.parse(rel(this.compactionOnce, ['sessions', 'list', '--json']));
  const row = rows.find((entry) => entry.id === SESSION);
  assert.ok(row, `got ${JSON.stringify(rows)}, want session ${SESSION}`);
  assert.equal(row.compaction_count, want, `got ${row.compaction_count}, want ${want}`);
});

Then(`${P} the stats show {int} compactions`, function (want) {
  const out = rel(this.compactionOnce, ['stats', '--since', 'all']);
  assert.match(out, new RegExp(`^Compactions: ${want} `, 'm'), `got ${out}, want ${want} compactions`);
});
