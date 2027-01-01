const { Given, When, Then, BeforeAll, AfterAll, After } = require('@cucumber/cucumber');
const assert = require('assert');
const fs = require('fs');
const os = require('os');
const path = require('path');
const { spawnSync } = require('child_process');

const tags = '@set-terminal-tab-title';
const harnessMarker = 'STUB-HARNESS-STARTED';
const runOnPseudoTerminal = `
import os, pty, sys
child, terminal = pty.fork()
if child == 0:
    os.execv(sys.argv[1], sys.argv[1:])
while True:
    try:
        chunk = os.read(terminal, 4096)
    except OSError:
        break
    if not chunk:
        break
    os.write(1, chunk)
sys.exit(os.waitstatus_to_exitcode(os.waitpid(child, 0)[1]))
`;
let buildDir;
let relBinary;

BeforeAll({ timeout: 600000 }, function () {
  buildDir = fs.mkdtempSync(path.join(os.tmpdir(), 'rel-title-bin-'));
  relBinary = path.join(buildDir, 'rel');
  const built = spawnSync('go', ['build', '-o', relBinary, './cmd/rel'], { encoding: 'utf8' });
  assert.strictEqual(built.status, 0, built.stderr);
});

AfterAll(function () {
  fs.rmSync(buildDir, { recursive: true, force: true });
});

After({ tags }, function () {
  fs.rmSync(this.terminalTitle.root, { recursive: true, force: true, maxRetries: 10, retryDelay: 100 });
});

function stubHarness(harness, marker, record) {
  const fs = require('fs');
  fs.writeFileSync(record, process.env.RELAJO_SESSION || '');
  if (harness === 'codex' && process.argv[2] === 'exec') {
    process.stdout.write(JSON.stringify({ type: 'thread.started', thread_id: 'ab\u001b\u0007cdefghij' }) + '\n');
  }
  process.stdout.write(marker + '\n');
}

Given('a titled machine with a stub claude and codex', function () {
  const root = fs.mkdtempSync(path.join(os.tmpdir(), 'rel-title-'));
  const world = { root, record: path.join(root, 'session'), db: path.join(root, 'relajo.db') };
  this.terminalTitle = world;
  for (const name of ['home', 'work', 'bin']) {
    world[name] = path.join(root, name);
    fs.mkdirSync(world[name]);
  }
  for (const harness of ['claude', 'codex']) {
    const script = `#!${process.execPath}\n(${stubHarness.toString()})(${[harness, harnessMarker, world.record].map((value) => JSON.stringify(value)).join(', ')});\n`;
    fs.writeFileSync(path.join(world.bin, harness), script, { mode: 0o755 });
  }
  const inherited = Object.entries(process.env).filter(([key]) => !key.startsWith('RELAJO_') && !key.startsWith('CLAUDE'));
  world.env = { ...Object.fromEntries(inherited), HOME: world.home, PATH: `${world.bin}${path.delimiter}${process.env.PATH}` };
});

function run(world, args, onTerminal) {
  const command = [relBinary, '--db', world.db, ...args];
  const argv = onTerminal ? ['python3', '-I', '-c', runOnPseudoTerminal, ...command] : command;
  const result = spawnSync(argv[0], argv.slice(1), { cwd: world.work, env: world.env, encoding: 'utf8', input: '', timeout: 60000 });
  const output = `${result.stdout}${result.stderr}`;
  assert.strictEqual(result.status, 0, output);
  return output;
}

function recordSession(world, harness) {
  run(world, ['sessions', 'start', harness, '--model', 'stub-model', '--', 'first task'], false);
  const listed = run(world, ['sessions', 'list'], false);
  const id = harness === 'claude' ? fs.readFileSync(world.record, 'utf8') : listed.match(/ab\u001b\u0007cdefghij/)?.[0];
  assert.ok(id, `got ${JSON.stringify(listed)}, want a recorded ${harness} session`);
  world.sessionId = id;
}

Given('a titled claude session with the alias {string}', function (alias) {
  recordSession(this.terminalTitle, 'claude');
  run(this.terminalTitle, ['sessions', 'alias', 'set', alias, this.terminalTitle.sessionId], false);
});

Given('a titled codex session whose id holds control characters', function () {
  recordSession(this.terminalTitle, 'codex');
});

When('the titled user runs {string} on a terminal', function (command) {
  this.terminalTitle.output = run(this.terminalTitle, command.split(' '), true);
});

When('the titled user runs {string} through a pipe', function (command) {
  this.terminalTitle.output = run(this.terminalTitle, command.split(' '), false);
});

When('the titled user resumes that session on a terminal', function () {
  this.terminalTitle.output = run(this.terminalTitle, ['sessions', 'resume', this.terminalTitle.sessionId], true);
});

function assertTitleBeforeHarness(output, label) {
  const want = `\u001b]2;${label} (${os.hostname()})\u0007`;
  const at = output.indexOf(want);
  assert.ok(at >= 0, `got ${JSON.stringify(output)}, want ${JSON.stringify(want)}`);
  const started = output.lastIndexOf(harnessMarker);
  assert.ok(started > at, `got ${JSON.stringify(output)}, want the title before the harness output`);
}

Then('the tab title {string} is set before the harness starts', function (label) {
  assertTitleBeforeHarness(this.terminalTitle.output, label);
});

Then('the tab title names the short id of the launched claude session', function () {
  const sessionId = fs.readFileSync(this.terminalTitle.record, 'utf8');
  assert.match(sessionId, /^[0-9a-f-]{36}$/);
  assertTitleBeforeHarness(this.terminalTitle.output, `${sessionId.slice(0, 8)} · claude`);
});

Then('the output holds no escape sequences', function () {
  const { output } = this.terminalTitle;
  assert.ok(!output.includes('\u001b'), `got ${JSON.stringify(output)}, want no escape sequences`);
});
