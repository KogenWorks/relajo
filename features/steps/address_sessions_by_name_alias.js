const { Given, When, Then, After, AfterAll } = require('@cucumber/cucumber');
const assert = require('assert');
const crypto = require('crypto');
const fs = require('fs');
const os = require('os');
const path = require('path');
const { spawnSync } = require('child_process');

let buildDir;
let relBinary;

function build() {
  if (relBinary) return;
  buildDir = fs.mkdtempSync(path.join(os.tmpdir(), 'rel-alias-bin-'));
  const target = path.join(buildDir, 'rel');
  const built = spawnSync('go', ['build', '-o', target, './cmd/rel'], { encoding: 'utf8' });
  assert.strictEqual(built.status, 0, built.stderr);
  relBinary = target;
}

AfterAll(function () {
  if (buildDir) fs.rmSync(buildDir, { recursive: true, force: true });
});

After(function () {
  if (this.alias) fs.rmSync(this.alias.root, { recursive: true, force: true, maxRetries: 10, retryDelay: 200 });
});

function machine(root, name, config) {
  const home = path.join(root, name, 'home');
  const bin = path.join(root, name, 'bin');
  fs.mkdirSync(path.join(home, '.config', 'relajo'), { recursive: true });
  fs.mkdirSync(bin, { recursive: true });
  fs.writeFileSync(path.join(home, '.config', 'relajo', 'config.toml'), `db = "${path.join(root, name, 'relajo.db')}"\n${config}`);
  fs.symlinkSync(relBinary, path.join(bin, 'rel'));
  const env = { HOME: home, PATH: `${bin}:/usr/bin:/bin:/usr/sbin:/sbin` };
  return { home, bin, env, dir: path.join(root, name) };
}

function rel(on, args, input = '') {
  return spawnSync(relBinary, args, { cwd: on.dir, env: on.env, encoding: 'utf8', input, timeout: 60000 });
}

function ok(on, args, input) {
  const result = rel(on, args, input);
  assert.strictEqual(result.status, 0, `got exit ${result.status} from rel ${args.join(' ')}: ${result.stdout}${result.stderr}, want 0`);
  return result.stdout;
}

function tool(on, name, args) {
  const request = { jsonrpc: '2.0', id: 1, method: 'tools/call', params: { name, arguments: args } };
  return JSON.parse(ok(on, ['mcp'], JSON.stringify(request) + '\n')).result;
}

function toolText(on, name, args) {
  const result = tool(on, name, args);
  assert.ok(!result.isError, `got error from ${name}: ${result.content[0].text}`);
  return result.content[0].text;
}

function transcriptLines(prompt) {
  const stamp = new Date().toISOString();
  return JSON.stringify({ type: 'user', timestamp: stamp, message: { content: prompt } }) + '\n';
}

function addSession(on) {
  const id = crypto.randomUUID();
  const transcript = path.join(on.dir, `${id}.jsonl`);
  fs.writeFileSync(transcript, transcriptLines(`repair ${id}`));
  ok(on, ['sessions', 'add', transcript, '--harness', 'claude', '--id', id]);
  return id;
}

function aliasTarget(on, name) {
  const line = ok(on, ['sessions', 'alias', 'list']).split('\n').find((entry) => entry.startsWith(`${name}:`));
  return line && /session=(\S+) host=(\S*)/.exec(line).slice(1);
}

function received(on, id, text) {
  return ok(on, ['message', 'list', '--session', id]).includes(text);
}

Given('a machine with a stub claude harness and an existing session', function () {
  build();
  const root = fs.mkdtempSync(path.join(os.tmpdir(), 'rel-alias-'));
  const local = machine(root, 'local', '');
  const startedLog = path.join(root, 'started');
  fs.writeFileSync(path.join(local.bin, 'claude'), `#!/bin/sh
id=""
while [ $# -gt 0 ]; do
  [ "$1" = "--session-id" ] && id=$2
  shift
done
[ -n "$id" ] || exit 0
mkdir -p "$HOME/.claude/projects/stub"
printf '%s\\n' '{"type":"user","timestamp":"${new Date().toISOString()}","message":{"content":"plan outreach"}}' > "$HOME/.claude/projects/stub/$id.jsonl"
echo "$id" > "${startedLog}"
`, { mode: 0o755 });
  this.alias = { root, local, startedLog };
  this.alias.existing = addSession(local);
});

When('a session is started under the alias {string}', { timeout: 90000 }, function (name) {
  const world = this.alias;
  ok(world.local, ['sessions', 'start', 'claude', '--model', 'stub-model', '--alias', name, '--', 'plan outreach']);
  world.started = fs.readFileSync(world.startedLog, 'utf8').trim();
});

Then('the alias {string} names the started session', function (name) {
  assert.strictEqual(aliasTarget(this.alias.local, name)?.[0], this.alias.started);
});

When('the alias {string} is moved to the existing session', function (name) {
  ok(this.alias.local, ['sessions', 'alias', 'set', name, this.alias.existing]);
});

Then('the alias {string} names the existing session only', function (name) {
  const { local, existing, started } = this.alias;
  assert.strictEqual(aliasTarget(local, name)?.[0], existing);
  assert.ok(!JSON.parse(ok(local, ['sessions', 'show', started])).aliases, 'got an alias on the old session, want none');
});

Then('check, message, show and fleet accept and display {string} for the existing session', { timeout: 90000 }, function (name) {
  const { local, existing } = this.alias;
  const check = ok(local, ['check', name]);
  assert.ok(check.startsWith(`${existing}:`) && check.includes(`alias=${name}`), `got ${check}, want ${existing} with alias=${name}`);
  ok(local, ['message', 'send', name, 'hello by name']);
  const messages = ok(local, ['message', 'list', '--session', name]);
  assert.ok(messages.includes(`receiver=${existing} receiver_alias=${name}`) && messages.includes('hello by name'), `got ${messages}, want the message with its alias`);
  const shown = JSON.parse(ok(local, ['sessions', 'show', name]));
  assert.strictEqual(shown.id, existing);
  assert.deepStrictEqual(shown.aliases, [name]);
  const fleet = ok(local, ['fleet']);
  assert.ok(fleet.includes(`session ${existing} alias=${name} `), `got ${fleet}, want ${existing} shown as ${name}`);
});

Then('the agent tools accept and display {string} for the existing session', { timeout: 90000 }, function (name) {
  const { local, existing } = this.alias;
  const status = toolText(local, 'relajo_status', { id: name });
  assert.ok(status.includes(`session=${existing}`) && status.includes(`alias=${name}`), status);
  toolText(local, 'relajo_message', { session: name, message: 'hello from a tool' });
  assert.ok(received(local, existing, 'hello from a tool'), 'got no tool message, want it');
  assert.ok(toolText(local, 'relajo_fleet', {}).includes(`alias=${name}`));
});

When('an agent names the started session {string} and then clears it', function (name) {
  const { local, started } = this.alias;
  toolText(local, 'relajo_alias', { name, session: started });
  assert.strictEqual(aliasTarget(local, name)?.[0], started);
  toolText(local, 'relajo_alias', { name });
});

Then('the alias {string} is unknown', function (name) {
  const { local } = this.alias;
  const result = rel(local, ['message', 'send', name, 'anyone']);
  assert.notStrictEqual(result.status, 0, result.stdout);
  assert.match(result.stdout, new RegExp(`unknown alias "${name}"`));
  assert.strictEqual(aliasTarget(local, name), undefined);
});

Given('two machines where {string} owns a session named {string}', function (host, name) {
  build();
  const root = fs.mkdtempSync(path.join(os.tmpdir(), 'rel-alias-'));
  const local = machine(root, 'local', `[hosts.${host}]\nssh = "bot@${host}"\n`);
  const owner = machine(root, host, '');
  const remote = `cd "${owner.dir}" && HOME="${owner.home}" PATH="${owner.env.PATH}" sh -c "$*"`;
  fs.writeFileSync(path.join(local.bin, 'ssh'), `#!/bin/sh
while [ "$1" != "bot@${host}" ]; do [ $# -gt 0 ] || exit 255; shift; done
shift
case "$*" in
*"sessions export"*)
  out=$(${remote}) || exit $?
  printf '%s\\n' "$out" | sed 's/"host":"${os.hostname()}"/"host":"${host}"/g' ;;
*) ${remote} ;;
esac
`, { mode: 0o755 });
  this.alias = { root, local, owner, host, name };
  this.alias.owned = addSession(owner);
  ok(owner, ['sessions', 'alias', 'set', name, this.alias.owned]);
});

When('the catalog of {string} is exported and imported locally', function (host) {
  const { local, owner } = this.alias;
  const exported = ok(owner, ['sessions', 'export']).replaceAll(`"host":"${os.hostname()}"`, `"host":"${host}"`);
  ok(local, ['sessions', 'import'], exported);
});

Then('the local machine resolves {string} to that session on {string} and messages it there', { timeout: 90000 }, function (name, host) {
  const { local, owner, owned } = this.alias;
  assert.deepStrictEqual(aliasTarget(local, name), [owned, host]);
  ok(local, ['message', 'send', name, 'across hosts']);
  assert.ok(received(owner, owned, 'across hosts'), 'got no message on the owning host, want it');
  const shown = JSON.parse(ok(local, ['sessions', 'show', name]));
  assert.strictEqual(shown.id, owned);
});

When('{string} moves {string} to another session and the local machine syncs', function (host, name) {
  const { local, owner } = this.alias;
  ok(local, ['sessions', 'sync', host]);
  this.alias.other = addSession(owner);
  ok(owner, ['sessions', 'alias', 'set', name, this.alias.other]);
  ok(local, ['sessions', 'sync', host]);
});

Then('the local machine resolves {string} to the other session on {string}', function (name, host) {
  assert.deepStrictEqual(aliasTarget(this.alias.local, name), [this.alias.other, host]);
});

When('{string} clears {string} and the local machine syncs', function (host, name) {
  const { local, owner } = this.alias;
  ok(owner, ['sessions', 'alias', 'clear', name]);
  ok(local, ['sessions', 'sync', host]);
});

Then('every command and tool given the alias {string} says it is unknown', { timeout: 90000 }, function (name) {
  const { local } = this.alias;
  const unknown = new RegExp(`unknown alias "${name}"`);
  for (const args of [['check', name], ['sessions', 'show', name], ['message', 'send', name, 'anyone'], ['sessions', 'stop', name]]) {
    const result = rel(local, args);
    assert.notStrictEqual(result.status, 0, `got success from rel ${args.join(' ')}: ${result.stdout}`);
    assert.match(result.stdout, unknown);
  }
  for (const [toolName, args] of [['relajo_status', { id: name }], ['relajo_message', { session: name, message: 'anyone' }]]) {
    const result = tool(local, toolName, args);
    assert.ok(result.isError, result.content[0].text);
    assert.match(result.content[0].text, unknown);
  }
});

Then('calls by UUID work without any alias in their output', { timeout: 90000 }, function () {
  const { local, existing } = this.alias;
  const check = ok(local, ['check', existing]);
  assert.match(check, /state=/);
  ok(local, ['message', 'send', existing, 'by uuid']);
  assert.ok(received(local, existing, 'by uuid'), 'got no message, want it');
  const outputs = [check, ok(local, ['sessions', 'show', existing]), ok(local, ['fleet']), ok(local, ['sessions', 'export']), toolText(local, 'relajo_status', { id: existing })];
  for (const output of outputs) assert.ok(!output.includes('alias'), `got ${output}, want no alias`);
  const missing = rel(local, ['check', crypto.randomUUID()]);
  assert.match(missing.stdout, /session not found/);
});
