const { Given, When, Then, After, AfterAll } = require('@cucumber/cucumber');
const assert = require('node:assert/strict');
const { spawnSync } = require('node:child_process');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const { DatabaseSync } = require('node:sqlite');

const P = 'honor-allow-bypass-on-open-and-resume:';
const BYPASS_ENV_NAME = /BYPASS|DANGEROUS|SKIP_PERMISSIONS/i;
const CODEX_FLAG = '--dangerously-bypass-approvals-and-sandbox';
const SKIP_FLAG = '--dangerously-skip-permissions';
const IDS = { claude: 'c-1', codex: 'x-1', agy: 'a-1' };

let buildDir;

function relBinary() {
  if (!buildDir) {
    const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'rel-bypass-bin-'));
    const built = spawnSync('go', ['build', '-o', path.join(dir, 'rel'), './cmd/rel'], { encoding: 'utf8', timeout: 100000 });
    assert.equal(built.status, 0, `go build ./cmd/rel: ${built.error ?? ''}${built.stderr}`);
    buildDir = dir;
  }
  return path.join(buildDir, 'rel');
}

function executable(file, body) {
  fs.writeFileSync(file, `#!/bin/sh\n${body}\n`, { mode: 0o755 });
}

function rel(world, args) {
  return spawnSync(world.rel, ['--db', world.db, ...args], {
    cwd: world.root, env: world.env, input: '', encoding: 'utf8', timeout: 30000,
  });
}

function report(args, result) {
  return `rel ${args.join(' ')}: exit ${result.status} ${result.error ?? ''}${result.stdout}${result.stderr}`;
}

After(function () {
  if (this.bypass) fs.rmSync(this.bypass.root, { recursive: true, force: true, maxRetries: 5, retryDelay: 100 });
});

AfterAll(function () {
  if (buildDir) fs.rmSync(buildDir, { recursive: true, force: true });
});

Given(`${P} a machine with stand-in claude, codex and agy sessions`, { timeout: 115000 }, function () {
  const root = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), 'rel-bypass-')));
  const bin = path.join(root, 'bin');
  const seen = path.join(root, 'seen');
  const world = {
    root,
    seen,
    rel: relBinary(),
    db: path.join(root, 'relajo.db'),
    env: { HOME: root, PATH: `${bin}:/usr/bin:/bin`, SHELL: path.join(bin, 'login-shell') },
  };
  this.bypass = world;
  for (const dir of [bin, seen, path.join(root, '.config', 'relajo')]) fs.mkdirSync(dir, { recursive: true });
  for (const harness of Object.keys(IDS)) {
    executable(path.join(bin, harness), `printf '%s\\n' "$@" > "${seen}/${harness}.args"\nenv > "${seen}/${harness}.env"`);
  }
  executable(path.join(bin, 'login-shell'), 'exec /bin/sh -c "$2"');
  executable(path.join(bin, 'ssh'), '[ "$1" = -t ] || exit 255\nexec /bin/sh -c "$3"');
  for (const [harness, id] of Object.entries(IDS)) {
    const transcript = path.join(root, `${harness}.jsonl`);
    fs.writeFileSync(transcript, `${JSON.stringify({ type: 'assistant', timestamp: new Date().toISOString() })}\n`);
    const args = ['sessions', 'add', transcript, '--harness', harness, '--id', id];
    const added = rel(world, args);
    assert.equal(added.status, 0, report(args, added));
  }
});

Given(`${P} the configuration sets allow_bypass to {word}`, function (value) {
  this.bypass.allow = value;
});

When(`${P} I {string} a {word} session`, { timeout: 60000 }, function (action, harness) {
  const world = this.bypass;
  const remote = action === 'resume on another host';
  const hosts = remote ? '[hosts.studio]\nssh = "studio-ssh"\n' : '';
  fs.writeFileSync(path.join(world.root, '.config', 'relajo', 'config.toml'), `allow_bypass = ${world.allow}\n${hosts}`);
  if (remote) {
    const database = new DatabaseSync(world.db);
    try {
      database.exec('PRAGMA busy_timeout = 10000');
      database.prepare("UPDATE sessions SET host = 'studio' WHERE id = ?").run(IDS[harness]);
    } finally {
      database.close();
    }
  }
  const args = {
    open: ['sessions', 'open', harness],
    resume: ['sessions', 'resume', IDS[harness]],
    'resume on another host': ['sessions', 'resume', IDS[harness]],
    'send a message to': ['sessions', 'resume', IDS[harness], '--message', 'go', '--model', 'stand-in-model'],
    start: ['sessions', 'start', harness, '--model', 'stand-in-model', '--', 'go'],
  }[action];
  for (const file of fs.readdirSync(world.seen)) fs.rmSync(path.join(world.seen, file));
  const result = rel(world, args);
  if (action !== 'start') assert.equal(result.status, 0, report(args, result));
  assert.ok(fs.existsSync(path.join(world.seen, `${harness}.env`)), `${harness} was not run: ${report(args, result)}`);
  world.ran = {
    command: report(args, result),
    args: fs.readFileSync(path.join(world.seen, `${harness}.args`), 'utf8').split('\n'),
    env: fs.readFileSync(path.join(world.seen, `${harness}.env`), 'utf8').split('\n'),
  };
});

function pair(args, flag, value) {
  return args.includes(`${flag}=${value}`) || args.some((arg, i) => arg === flag && args[i + 1] === value);
}

function claudeBypass({ args }) {
  return args.includes(SKIP_FLAG) || pair(args, '--permission-mode', 'bypassPermissions');
}

function bypassEnv({ env }) {
  return env.filter((line) => BYPASS_ENV_NAME.test(line.split('=')[0]));
}

function shown(ran) {
  return `${ran.command}\nharness arguments: ${JSON.stringify(ran.args)}\nbypass environment: ${JSON.stringify(bypassEnv(ran))}`;
}

Then(`${P} claude gets bypass permissions and the bypass environment flag`, function () {
  const { ran } = this.bypass;
  assert.ok(claudeBypass(ran), `no bypass permissions: ${shown(ran)}`);
  assert.ok(!pair(ran.args, '--permission-mode', 'auto'), `auto mode: ${shown(ran)}`);
  assert.ok(bypassEnv(ran).some((line) => !line.endsWith('=')), `no bypass environment flag: ${shown(ran)}`);
});

Then(`${P} claude gets no bypass permissions and no bypass environment flag`, function () {
  const { ran } = this.bypass;
  assert.ok(!claudeBypass(ran), `bypass permissions: ${shown(ran)}`);
  assert.deepEqual(bypassEnv(ran), [], shown(ran));
});

Then(`${P} codex gets its bypass flag`, function () {
  const { ran } = this.bypass;
  assert.ok(ran.args.includes(CODEX_FLAG), shown(ran));
});

Then(`${P} codex gets no bypass flag`, function () {
  const { ran } = this.bypass;
  assert.ok(!ran.args.includes(CODEX_FLAG), shown(ran));
});

Then(`${P} agy gets neither the headless bypass flag nor Auto mode`, function () {
  const { ran } = this.bypass;
  assert.ok(!ran.args.includes(SKIP_FLAG), shown(ran));
  assert.ok(!pair(ran.args, '--mode', 'auto'), shown(ran));
});

Then(`${P} agy gets the headless bypass flag`, function () {
  const { ran } = this.bypass;
  assert.ok(ran.args.includes(SKIP_FLAG), shown(ran));
});
