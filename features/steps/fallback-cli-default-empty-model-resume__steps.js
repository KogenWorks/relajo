const assert = require('node:assert/strict');
const crypto = require('node:crypto');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const { spawnSync } = require('node:child_process');
const { Given, When, Then, After } = require('@cucumber/cucumber');

const prefix = 'fallback-cli-default-empty-model-resume: ';

const fakeHarness = `#!${process.execPath}
const fs = require('node:fs');
const path = require('node:path');
const call = { harness: path.basename(process.argv[1]), args: process.argv.slice(2) };
fs.appendFileSync(process.env.FAKE_RECORD, JSON.stringify(call) + '\\n');
`;

After(function () {
  if (this.emptyModel) fs.rmSync(this.emptyModel.root, { recursive: true, force: true, maxRetries: 10, retryDelay: 100 });
});

function rel(world, ...args) {
  return spawnSync(world.rel, ['--db', world.db, ...args], {
    cwd: world.work, env: world.env, input: '', encoding: 'utf8', timeout: 60000,
  });
}

function relOk(world, ...args) {
  const result = rel(world, ...args);
  assert.equal(result.status, 0, `rel ${args.join(' ')} exited ${result.status}: ${result.stdout}${result.stderr}`);
  return result;
}

function addSession(world, harness) {
  const id = crypto.randomUUID();
  const transcript = path.join(world.root, `${id}.jsonl`);
  const entry = {
    type: 'assistant',
    timestamp: new Date(Date.now() - 5 * 60 * 1000).toISOString(),
    message: { role: 'assistant', stop_reason: 'end_turn', content: [{ type: 'text', text: 'waiting' }] },
  };
  fs.writeFileSync(transcript, `${JSON.stringify(entry)}\n`);
  relOk(world, 'sessions', 'add', transcript, '--harness', harness, '--id', id);
  return id;
}

Given(prefix + 'a {string} session with no stored model and a cheap tier only for {string}', { timeout: 110000 }, function (harness, other) {
  const root = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), 'rel-empty-model-')));
  const home = path.join(root, 'home');
  const work = path.join(root, 'work');
  const bin = path.join(root, 'bin');
  for (const dir of [path.join(home, '.config', 'relajo'), work, bin]) fs.mkdirSync(dir, { recursive: true });
  const inherited = Object.entries(process.env).filter(([key]) => !/^(RELAJO_|CLAUDE|CODEX_|ANTIGRAVITY_)/.test(key));
  const record = path.join(root, 'calls.jsonl');
  const world = {
    root,
    work,
    record,
    rel: path.join(root, 'rel'),
    db: path.join(root, 'relajo.db'),
    env: {
      ...Object.fromEntries(inherited),
      HOME: home,
      XDG_CONFIG_HOME: path.join(home, '.config'),
      PATH: `${bin}${path.delimiter}${process.env.PATH}`,
      FAKE_RECORD: record,
    },
  };
  this.emptyModel = world;
  fs.writeFileSync(path.join(home, '.config', 'relajo', 'config.toml'), `[tiers.cheap]\nharness = "${other}"\nmodel = "other-harness-model"\n`);
  for (const name of ['claude', 'codex']) fs.writeFileSync(path.join(bin, name), fakeHarness, { mode: 0o755 });
  const built = spawnSync('go', ['build', '-o', world.rel, './cmd/rel'], { encoding: 'utf8' });
  assert.equal(built.status, 0, built.stderr);
  world.session = addSession(world, harness);
});

Given(prefix + 'a handoff sent with --then-notify naming that session', function () {
  const world = this.emptyModel;
  const requester = addSession(world, 'claude');
  const receiver = addSession(world, 'claude');
  const sent = relOk(world, 'message', 'send', '--from', requester, '--then-notify', world.session, receiver, 'run the checks');
  const handoff = /^handoff=(\S+)$/m.exec(sent.stdout + sent.stderr);
  assert.ok(handoff, `got ${sent.stdout}${sent.stderr}, want a handoff= line`);
  world.handoff = handoff[1];
  assert.ok(!fs.existsSync(world.record), 'got a harness run before the handoff was done');
});

When(prefix + 'I resume that session with the message {string}', { timeout: 70000 }, function (message) {
  const world = this.emptyModel;
  world.result = rel(world, 'sessions', 'resume', world.session, '--message', message);
});

When(prefix + 'the handoff is marked done', { timeout: 70000 }, function () {
  const world = this.emptyModel;
  world.result = rel(world, 'message', 'handoff', 'done', world.handoff);
});

Then(prefix + '{string} is resumed once with {string} and no model', function (harness, text) {
  const world = this.emptyModel;
  const output = `${world.result.stdout}${world.result.stderr}`;
  const calls = fs.existsSync(world.record) ? fs.readFileSync(world.record, 'utf8').trim().split('\n').map((line) => JSON.parse(line)) : [];
  assert.equal(calls.length, 1, `got calls ${JSON.stringify(calls)}, want one ${harness} resume; rel said: ${output}`);
  const [call] = calls;
  const seen = JSON.stringify(call);
  assert.equal(call.harness, harness, seen);
  assert.ok(call.args.includes('--resume') || call.args.includes('resume'), `got ${seen}, want a resume`);
  assert.ok(call.args.includes(world.session), `got ${seen}, want session ${world.session}`);
  assert.ok(call.args.some((arg) => arg.includes(text)), `got ${seen}, want a prompt containing ${text}`);
  assert.deepEqual(call.args.filter((arg) => arg === '-m' || arg.startsWith('--model')), [], `got ${seen}, want no model`);
  assert.equal(world.result.status, 0, output);
});
