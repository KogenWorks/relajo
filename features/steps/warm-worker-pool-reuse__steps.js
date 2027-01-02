const assert = require('node:assert/strict');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const { execFileSync, spawnSync } = require('node:child_process');
const { Given, When, Then, After } = require('@cucumber/cucumber');

const prefix = 'warm-pool: ';
const oldSession = '11111111-2222-4333-8444-555555555555';
const oldAnswer = 'ledger totals live in ledger.go';
let builtRel;

function buildRel() {
  if (!builtRel) {
    const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'rel-warm-bin-'));
    builtRel = path.join(dir, 'rel');
    execFileSync('go', ['build', '-o', builtRel, './cmd/rel'], { stdio: 'pipe' });
    process.on('exit', () => fs.rmSync(dir, { recursive: true, force: true }));
  }
  return builtRel;
}

const fakeClaude = `#!${process.execPath}
const fs = require('node:fs');
const path = require('node:path');
const args = process.argv.slice(2);
const after = (flag) => (args.includes(flag) ? args[args.indexOf(flag) + 1] : undefined);
const resumed = after('--resume');
const session = resumed || after('--session-id');
const prompt = args[args.length - 1];
fs.appendFileSync(process.env.FAKE_RECORD, JSON.stringify({ resumed: resumed || '', session, prompt }) + '\\n');
const dir = path.join(process.env.HOME, '.claude', 'projects', 'work');
fs.mkdirSync(dir, { recursive: true });
const timestamp = new Date().toISOString();
const usage = { input_tokens: 10, output_tokens: 20, cache_read_input_tokens: 1200, cache_creation_input_tokens: 34 };
const answer = { type: 'assistant', timestamp, message: { role: 'assistant', content: [{ type: 'text', text: 'done' }], usage } };
const asked = { type: 'user', timestamp, message: { role: 'user', content: prompt } };
fs.appendFileSync(path.join(dir, session + '.jsonl'), JSON.stringify(asked) + '\\n' + JSON.stringify(answer) + '\\n');
process.stdout.write(JSON.stringify(answer) + '\\n');
process.stdout.write(JSON.stringify({ type: 'result', subtype: 'success', result: 'done', session_id: session, usage }) + '\\n');
`;

const config = `[tiers.cheap]
harness = "claude"
model = "claude-haiku-4-5"

[[tiers.warmpool.candidates]]
harness = "claude"
model = "claude-haiku-4-5"
`;

Given(prefix + 'a machine with a stand-in claude', { timeout: 110000 }, function () {
  const root = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), 'warm-')));
  const home = path.join(root, 'home');
  const work = path.join(root, 'work');
  const bin = path.join(root, 'bin');
  for (const dir of [path.join(home, '.config', 'relajo'), work, bin]) fs.mkdirSync(dir, { recursive: true });
  fs.writeFileSync(path.join(bin, 'claude'), fakeClaude, { mode: 0o755 });
  fs.writeFileSync(path.join(home, '.config', 'relajo', 'config.toml'), config);
  const inherited = Object.entries(process.env)
    .filter(([key]) => !['RELAJO_', 'CLAUDE', 'CODEX_', 'ANTIGRAVITY_'].some((start) => key.startsWith(start)));
  const record = path.join(root, 'record.jsonl');
  this.warmPool = {
    root, work, record, rel: buildRel(), db: path.join(root, 'rel.db'),
    env: {
      ...Object.fromEntries(inherited),
      HOME: home,
      XDG_CONFIG_HOME: path.join(home, '.config'),
      PATH: `${bin}${path.delimiter}${process.env.PATH}`,
      FAKE_RECORD: record,
    },
  };
});

function rel(world, args, input) {
  const result = spawnSync(world.warmPool.rel, ['--db', world.warmPool.db, ...args], {
    cwd: world.warmPool.work, env: world.warmPool.env, input, encoding: 'utf8', timeout: 60000,
  });
  assert.equal(result.status, 0, `rel ${args.join(' ')} exited ${result.status}: ${result.stdout}${result.stderr}`);
  return result.stdout;
}

const launches = (world) => fs.readFileSync(world.warmPool.record, 'utf8').trim().split('\n').map((line) => JSON.parse(line));

When(prefix + 'the task {string} is started on key {string} with --reuse', { timeout: 110000 }, function (task, key) {
  this.warmPool.output = rel(this, ['sessions', 'start', 'claude', '--alias', key, '--reuse', '--', task]);
});

function spawnAndWait(world, args) {
  const request = JSON.stringify({
    jsonrpc: '2.0', id: 1, method: 'tools/call',
    params: { name: 'relajo_spawn', arguments: { cwd: world.warmPool.work, ...args } },
  });
  const { result } = JSON.parse(rel(world, ['mcp'], `${request}\n`).trim().split('\n')[0]);
  assert.ok(!result.isError, `relajo_spawn failed: ${result.content[0].text}`);
  const job = result.content[0].text.match(/job-[\w-]+/)[0];
  world.warmPool.output = rel(world, ['job', 'wait', job, '--timeout', '45s']);
}

When(prefix + 'relajo_spawn runs {string} on key {string} with the pool tier', { timeout: 110000 }, function (task, key) {
  spawnAndWait(this, { task, alias: key, tier: 'warmpool' });
});

When(prefix + 'relajo_spawn runs {string} on key {string} with reuse', { timeout: 110000 }, function (task, key) {
  spawnAndWait(this, { task, alias: key, tier: 'cheap', reuse: true });
});

Then(prefix + 'the second worker resumed the first session with the task {string}', function (task) {
  const [first, second, ...rest] = launches(this);
  assert.deepEqual(rest, []);
  assert.equal(second.resumed, first.session, `second launch got ${JSON.stringify(second)}, want a resume of ${first.session}`);
  assert.equal(second.prompt, task);
});

Given(prefix + 'key {string} names a(n) {word} session', { timeout: 110000 }, function (key, condition) {
  const age = condition === 'expired' ? 3 * 60 * 60000 : 60000;
  const timestamp = new Date(Date.now() - age).toISOString();
  const input = condition === 'bloated' ? 160000 : 5000;
  const entries = [
    { type: 'user', timestamp, message: { role: 'user', content: 'map the ledger' } },
    {
      type: 'assistant', timestamp,
      message: { role: 'assistant', content: [{ type: 'text', text: oldAnswer }], usage: { input_tokens: input, output_tokens: 10 } },
    },
  ];
  if (condition === 'stuck') {
    for (const id of ['a', 'b', 'c']) {
      entries.push(
        { type: 'assistant', timestamp, message: { role: 'assistant', content: [{ type: 'tool_use', id, name: 'Bash', input: { command: 'make' } }] } },
        { type: 'user', timestamp, message: { role: 'user', content: [{ type: 'tool_result', tool_use_id: id, is_error: true, content: 'boom' }] } },
      );
    }
  }
  const transcript = path.join(this.warmPool.work, 'old.jsonl');
  fs.writeFileSync(transcript, entries.map((entry) => JSON.stringify(entry) + '\n').join(''));
  rel(this, ['sessions', 'add', transcript, '--harness', 'claude', '--id', oldSession]);
  rel(this, ['sessions', 'alias', 'set', key, oldSession]);
});

Then(prefix + 'a fresh worker was started with the summary of the old session and the task {string}', function (task) {
  const [only, ...rest] = launches(this);
  assert.deepEqual(rest, []);
  assert.equal(only.resumed, '', `got a resume of ${only.resumed}, want a fresh session`);
  assert.notEqual(only.session, oldSession);
  assert.ok(only.prompt.includes(oldAnswer), `prompt got ${only.prompt}, want the old summary`);
  assert.ok(only.prompt.includes(task), `prompt got ${only.prompt}, want the task`);
});

Then(prefix + 'key {string} now names the fresh session', function (key) {
  const listed = rel(this, ['sessions', 'alias', 'list']);
  const line = listed.split('\n').find((entry) => entry.includes(key));
  assert.ok(line && line.includes(launches(this)[0].session), `alias list got ${listed}`);
});

Then(prefix + 'the output reports {string} with {int} cache read and {int} cache write tokens', function (decision, read, write) {
  const reports = this.warmPool.output.split('\n').filter((line) => line.includes('"relajo_reuse"')).map((line) => JSON.parse(line));
  assert.equal(reports.length, 1, `output got ${this.warmPool.output}, want one reuse report`);
  const [report] = reports;
  assert.equal(report.decision, decision);
  assert.equal(report.cache_read_tokens, read);
  assert.equal(report.cache_write_tokens, write);
  assert.equal(report.session_id, launches(this).at(-1).session);
});

Then(prefix + 'the job result reports {string} with {int} cache read and {int} cache write tokens', function (decision, read, write) {
  const want = `reuse=${decision} session_id=${launches(this).at(-1).session} cache_read_tokens=${read} cache_write_tokens=${write}`;
  assert.ok(this.warmPool.output.includes(want), `job wait got ${this.warmPool.output}, want ${want}`);
});

After(function () {
  if (this.warmPool) {
    fs.rmSync(this.warmPool.root, { recursive: true, force: true, maxRetries: 5, retryDelay: 100 });
  }
});
