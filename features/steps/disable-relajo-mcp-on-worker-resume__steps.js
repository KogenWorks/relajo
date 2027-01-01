const assert = require('node:assert/strict');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const { execFileSync, spawnSync } = require('node:child_process');
const { Given, When, Then, After } = require('@cucumber/cucumber');

const prefix = 'resume-mcp: ';
let builtRel;

function buildRel() {
  if (!builtRel) {
    const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'rel-bin-'));
    builtRel = path.join(dir, 'rel');
    execFileSync('go', ['build', '-o', builtRel, './cmd/rel'], { stdio: 'pipe' });
    process.on('exit', () => fs.rmSync(dir, { recursive: true, force: true }));
  }
  return builtRel;
}

const fakeHarness = `#!${process.execPath}
const fs = require('node:fs');
const path = require('node:path');
const harness = path.basename(process.argv[1]);
const argv = process.argv.slice(2);
const record = { harness, argv };
const agent = argv.find((_, index) => argv[index - 1] === '--agent');
if (agent) {
  const file = path.join(process.env.HOME, '.gemini', 'config', 'agents', agent + '.md');
  record.agentHeader = fs.readFileSync(file, 'utf8').split(/^---$/m)[1];
}
fs.appendFileSync(process.env.FAKE_RECORD, JSON.stringify(record) + '\\n');
if (harness === 'codex') process.stdout.write(JSON.stringify({ type: 'thread.started', thread_id: 'recorded-codex' }) + '\\n');
if (harness === 'agy') process.stdout.write(JSON.stringify({ conversation_id: 'recorded-agy' }) + '\\n');
`;

function setUp(world, harness) {
  const root = fs.mkdtempSync(path.join(os.tmpdir(), 'resume-mcp-'));
  const home = path.join(root, 'home');
  const work = path.join(root, 'work');
  const bin = path.join(root, 'bin');
  for (const dir of [path.join(home, '.config', 'relajo'), work, bin]) fs.mkdirSync(dir, { recursive: true });
  for (const name of ['claude', 'codex', 'agy']) fs.writeFileSync(path.join(bin, name), fakeHarness, { mode: 0o755 });
  const inherited = Object.entries(process.env).filter(([key]) => !key.startsWith('RELAJO_') && !key.startsWith('CLAUDE'));
  const record = path.join(root, 'record.jsonl');
  world.resumeMcp = {
    root, home, work, record, harness,
    rel: buildRel(),
    db: path.join(root, 'rel.db'),
    env: {
      ...Object.fromEntries(inherited),
      HOME: home,
      XDG_CONFIG_HOME: path.join(home, '.config'),
      PATH: `${bin}${path.delimiter}${process.env.PATH}`,
      FAKE_RECORD: record,
    },
  };
  return world.resumeMcp;
}

function rel(state, ...args) {
  const result = spawnSync(state.rel, ['--db', state.db, ...args], {
    cwd: state.work, env: state.env, input: '', encoding: 'utf8', timeout: 60000,
  });
  assert.equal(result.status, 0, `rel ${args.join(' ')} exited ${result.status}: ${result.stdout}${result.stderr}`);
  return result.stdout;
}

function startWorker(world, harness, flags) {
  const state = setUp(world, harness);
  rel(state, 'sessions', 'start', harness, '--model', 'stand-in-model', ...flags, '--', 'first task');
  const listed = rel(state, 'sessions', 'list');
  const found = listed.match(/recorded-(codex|agy)|[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}/);
  assert.ok(found, listed);
  state.session = found[0];
  fs.rmSync(state.record);
  fs.rmSync(path.join(state.home, '.gemini', 'config', 'agents'), { recursive: true, force: true });
}

Given(prefix + 'a {string} leaf worker started without asking for Relajo MCP', { timeout: 120000 }, function (harness) {
  startWorker(this, harness, []);
});

Given(prefix + 'a {string} leaf worker started asking for Relajo MCP', { timeout: 120000 }, function (harness) {
  startWorker(this, harness, ['--mcp']);
});

Given(prefix + 'an interactive {string} orchestrator session', { timeout: 120000 }, function (harness) {
  const state = setUp(this, harness);
  state.session = '11111111-2222-3333-4444-555555555555';
  rel(state, 'sessions', 'add', path.join(state.work, 'transcript.jsonl'), '--harness', harness, '--id', state.session, '--kind', 'interactive');
});

When(prefix + 'the session is resumed headlessly from the shell', { timeout: 120000 }, function () {
  rel(this.resumeMcp, 'sessions', 'resume', this.resumeMcp.session, '--message', 'next step', '--model', 'stand-in-model', '--effort', 'low');
});

When(prefix + 'the session is resumed interactively', { timeout: 120000 }, function () {
  rel(this.resumeMcp, 'sessions', 'resume', this.resumeMcp.session);
});

When(prefix + 'a message arrives that wakes the session', { timeout: 120000 }, function () {
  rel(this.resumeMcp, 'message', 'send', this.resumeMcp.session, 'next step', '--wake');
});

function resumedCall(state) {
  assert.ok(fs.existsSync(state.record), 'the session was never resumed');
  const calls = fs.readFileSync(state.record, 'utf8').trim().split('\n').map((line) => JSON.parse(line));
  assert.equal(calls.length, 1, JSON.stringify(calls));
  assert.equal(calls[0].harness, state.harness);
  assert.ok(calls[0].argv.includes(state.session), JSON.stringify(calls[0]));
  return calls[0];
}

function codexOverrides(argv) {
  return argv.filter((_, index) => argv[index - 1] === '-c' || argv[index - 1] === '--config');
}

Then(prefix + 'the resumed {string} does not load Relajo MCP', function (harness) {
  const { argv, agentHeader } = resumedCall(this.resumeMcp);
  if (harness === 'claude') {
    assert.ok(argv.includes('--strict-mcp-config'), argv.join(' '));
    assert.ok(!argv.includes('--mcp-config'), argv.join(' '));
  } else if (harness === 'codex') {
    assert.ok(codexOverrides(argv).includes('mcp_servers.relajo.enabled=false'), argv.join(' '));
    assert.ok(codexOverrides(argv).includes('mcp_servers.relajo.command="rel"'), argv.join(' '));
  } else {
    assert.match(agentHeader ?? '', /^inheritMcp:[ ]*false[ ]*$/m, argv.join(' '));
  }
});

Then(prefix + 'the resumed {string} keeps its MCP setup', function (harness) {
  assert.equal(this.resumeMcp.harness, harness);
  const { argv } = resumedCall(this.resumeMcp);
  assert.ok(!argv.includes('--strict-mcp-config'), argv.join(' '));
  assert.ok(!argv.includes('--agent'), argv.join(' '));
  assert.ok(!codexOverrides(argv).some((value) => value.startsWith('mcp_servers.relajo')), argv.join(' '));
});

After(function () {
  if (this.resumeMcp) {
    fs.rmSync(this.resumeMcp.root, { recursive: true, force: true, maxRetries: 5, retryDelay: 100 });
  }
});
