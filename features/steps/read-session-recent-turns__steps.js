const { Given, When, Then, After } = require('@cucumber/cucumber');
const assert = require('node:assert/strict');
const crypto = require('node:crypto');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const { spawnSync } = require('node:child_process');

const fakeKey = ['sk', crypto.randomBytes(12).toString('hex')].join('-');
const fakeAssignedValue = crypto.randomBytes(8).toString('hex');

After(function () {
  if (this.recentTurns) fs.rmSync(this.recentTurns.root, { recursive: true, force: true, maxRetries: 10, retryDelay: 200 });
});

function machine(root, relBinary, name, config) {
  const dir = path.join(root, name);
  const home = path.join(dir, 'home');
  const bin = path.join(dir, 'bin');
  fs.mkdirSync(path.join(home, '.config', 'relajo'), { recursive: true });
  fs.mkdirSync(bin, { recursive: true });
  fs.writeFileSync(path.join(home, '.config', 'relajo', 'config.toml'), `db = "${path.join(dir, 'relajo.db')}"\n${config}`);
  fs.symlinkSync(relBinary, path.join(bin, 'rel'));
  return { dir, bin, env: { HOME: home, PATH: `${bin}:/usr/bin:/bin` } };
}

Given('a relajo workstation with a remote host {string} for reading turns', { timeout: 600000 }, function (remote) {
  const root = fs.mkdtempSync(path.join(os.tmpdir(), 'rel-turns-'));
  this.recentTurns = { root, sessions: {} };
  const relBinary = path.join(root, 'rel');
  const built = spawnSync('go', ['build', '-o', relBinary, './cmd/rel'], { encoding: 'utf8' });
  assert.equal(built.status, 0, built.stderr);
  const other = machine(root, relBinary, remote, '');
  const workstation = machine(root, relBinary, 'workstation', `[hosts.${remote}]\nssh = "bot@${remote}"\n`);
  fs.writeFileSync(path.join(workstation.bin, 'ssh'), `#!/bin/sh
while [ $# -gt 0 ]; do
  case "$1" in bot@${remote}) break ;; esac
  shift
done
[ $# -gt 0 ] || exit 255
shift
remote() { cd "${other.dir}" && HOME="${other.env.HOME}" PATH="${other.env.PATH}" sh -c "$*"; }
case "$*" in
*"sessions export"*) out=$(remote "$*") || exit $?
  printf '%s\\n' "$out" | sed 's/"host":"${os.hostname()}"/"host":"${remote}"/g' ;;
*) remote "$*" ;;
esac
`, { mode: 0o755 });
  Object.assign(this.recentTurns, { workstation, [remote]: other });
});

function rel(on, args, input) {
  return spawnSync(path.join(on.bin, 'rel'), args, { cwd: on.dir, env: on.env, input, encoding: 'utf8', timeout: 60000 });
}

function ok(on, args) {
  const result = rel(on, args);
  assert.equal(result.status, 0, `rel ${args.join(' ')}: got ${result.stdout}${result.stderr}, want exit 0`);
  return result.stdout;
}

function addLongSession(world, on, alias) {
  const id = crypto.randomUUID();
  const transcript = path.join(on.dir, `${id}.jsonl`);
  const user = (content) => ({ type: 'user', message: { role: 'user', content } });
  const assistant = (content) => ({ type: 'assistant', message: { role: 'assistant', content } });
  const text = (value) => ({ type: 'text', text: value });
  const lines = [
    user('OLD_QUESTION'),
    assistant([text('OLD_ANSWER')]),
    user(`LATEST_QUESTION please use ${fakeKey} ${'q '.repeat(20000)}`),
    assistant([{ type: 'thinking', thinking: 'HIDDEN_THINKING' }, { type: 'tool_use', id: 't1', name: 'Bash', input: { command: 'HIDDEN_COMMAND' } }]),
    user([{ type: 'tool_result', tool_use_id: 't1', content: `HIDDEN_RESULT ${'r'.repeat(50000)}` }]),
    assistant([text(`Working on it. password=${fakeAssignedValue} ${'w '.repeat(20000)}`)]),
    assistant([text('FINAL_DECISION ship it')]),
  ];
  fs.writeFileSync(transcript, lines.map((line) => JSON.stringify({ timestamp: new Date().toISOString(), ...line })).join('\n') + '\n');
  ok(on, ['sessions', 'add', transcript, '--harness', 'claude', '--id', id]);
  ok(on, ['sessions', 'alias', 'set', alias, id]);
  world.sessions[alias] = { id, transcript };
}

Given('the workstation has a long session with secrets aliased {string}', { timeout: 90000 }, function (alias) {
  addLongSession(this.recentTurns, this.recentTurns.workstation, alias);
});

Given('{string} has a long session with secrets aliased {string}', { timeout: 90000 }, function (remote, alias) {
  addLongSession(this.recentTurns, this.recentTurns[remote], alias);
});

Given('the transcript of {string} is deleted', function (alias) {
  fs.rmSync(this.recentTurns.sessions[alias].transcript);
});

Given('the transcript of {string} is overwritten with text that is not a transcript', function (alias) {
  fs.writeFileSync(this.recentTurns.sessions[alias].transcript, 'not json\n');
});

function readBoth(on, alias) {
  const cli = rel(on, ['sessions', 'tail', alias, '--turns', '2']);
  const request = { jsonrpc: '2.0', id: 1, method: 'tools/call', params: { name: 'relajo_sessions', arguments: { tail: alias, limit: 2 } } };
  const served = rel(on, ['mcp'], `${JSON.stringify(request)}\n`);
  assert.equal(served.status, 0, served.stderr);
  const { result } = JSON.parse(served.stdout.trim());
  return [
    { surface: 'command line', failed: cli.status !== 0, text: cli.stdout + cli.stderr },
    { surface: 'MCP', failed: result.isError, text: result.content[0].text },
  ];
}

When('the last 2 turns of {string} are read from the command line and over MCP', { timeout: 90000 }, function (alias) {
  this.recentTurns.readings = readBoth(this.recentTurns.workstation, alias);
});

Then('both readings hold only the last user and assistant turns of that session', function () {
  for (const { surface, failed, text } of this.recentTurns.readings) {
    assert.equal(failed, false, `${surface}: got ${text}, want success`);
    for (const wanted of ['[user', 'LATEST_QUESTION', '[assistant', 'Working on it', 'FINAL_DECISION ship it']) {
      assert.ok(text.includes(wanted), `${surface}: got ${text}, want ${wanted}`);
    }
    for (const unwanted of ['OLD_QUESTION', 'OLD_ANSWER', 'HIDDEN_', 'tool_use', '"message"']) {
      assert.ok(!text.includes(unwanted), `${surface}: got ${text}, want no ${unwanted}`);
    }
  }
});

Then('both readings are redacted and stay within {int} bytes', function (cap) {
  for (const { surface, text } of this.recentTurns.readings) {
    assert.ok(!text.includes(fakeKey) && !text.includes(fakeAssignedValue), `${surface}: got a secret in ${text}, want none`);
    assert.ok(text.includes('[REDACTED]'), `${surface}: got ${text}, want [REDACTED]`);
    assert.ok(Buffer.byteLength(text) <= cap, `${surface}: got ${Buffer.byteLength(text)} bytes, want at most ${cap}`);
  }
});

Then('reading {string} fails from the command line and over MCP mentioning {string}', { timeout: 90000 }, function (alias, reason) {
  for (const { surface, failed, text } of readBoth(this.recentTurns.workstation, alias)) {
    assert.equal(failed, true, `${surface}: got success ${text}, want failure`);
    assert.ok(text.includes(reason), `${surface}: got ${text}, want ${reason}`);
  }
});
