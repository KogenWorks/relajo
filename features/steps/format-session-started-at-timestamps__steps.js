const { Given, When, Then, After } = require('@cucumber/cucumber');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const { spawnSync } = require('node:child_process');

const prefix = 'format-session-started-at-timestamps:';

After(function () {
  if (this.startedAt) fs.rmSync(this.startedAt.root, { recursive: true, force: true, maxRetries: 10, retryDelay: 200 });
});

function machine(world, name, timeZone, hosts) {
  const dir = path.join(world.root, name);
  const home = path.join(dir, 'home');
  const bin = path.join(dir, 'bin');
  fs.mkdirSync(path.join(home, '.config', 'relajo'), { recursive: true });
  fs.mkdirSync(bin, { recursive: true });
  const configured = hosts.map((host) => `[hosts.${host}]\nssh = "bot@${host}"\n`).join('');
  fs.writeFileSync(path.join(home, '.config', 'relajo', 'config.toml'), `db = "${path.join(dir, 'relajo.db')}"\n${configured}`);
  fs.symlinkSync(world.binary, path.join(bin, 'rel'));
  return { dir, bin, env: { HOME: home, PATH: `${bin}:/usr/bin:/bin`, TZ: timeZone } };
}

function workstation(timeZone, remoteName) {
  const root = fs.mkdtempSync(path.join(os.tmpdir(), 'rel-started-at-'));
  const world = { root, binary: path.join(root, 'rel') };
  const built = spawnSync('go', ['build', '-o', world.binary, './cmd/rel'], { encoding: 'utf8', timeout: 100000 });
  assert.equal(built.status, 0, `got go build exit ${built.status}: ${built.stderr}, want 0`);
  world.local = machine(world, 'workstation', timeZone, remoteName ? [remoteName] : []);
  if (remoteName) {
    world.remote = machine(world, remoteName, timeZone, []);
    const { dir, env } = world.remote;
    const onRemote = `cd "${dir}" && HOME="${env.HOME}" PATH="${env.PATH}" sh -c "$*"`;
    fs.writeFileSync(path.join(world.local.bin, 'ssh'), `#!/bin/sh
while [ $# -gt 0 ]; do
  case "$1" in bot@*) break ;; esac
  shift
done
shift
case "$*" in
*"sessions export"*) out=$(${onRemote}) || exit $?
  printf '%s\\n' "$out" | sed 's/"host":"${os.hostname()}"/"host":"${remoteName}"/g' ;;
*) ${onRemote} ;;
esac
`, { mode: 0o755 });
  }
  return world;
}

function run(on, args, input) {
  const result = spawnSync(path.join(on.bin, 'rel'), args, { cwd: on.dir, env: on.env, input, encoding: 'utf8', timeout: 30000 });
  assert.equal(result.status, 0, `got exit ${result.status} from rel ${args.join(' ')}: ${result.stdout}${result.stderr}, want 0`);
  return result.stdout;
}

function addSession(on, id, startedAt) {
  const transcript = path.join(on.dir, `${id}.jsonl`);
  if (startedAt) {
    const line = { type: 'user', timestamp: startedAt, message: { content: `repair ${id}` } };
    fs.writeFileSync(transcript, `${JSON.stringify(line)}\n`);
  }
  run(on, ['sessions', 'add', transcript, '--harness', 'claude', '--id', id]);
}

function show(on, id) {
  return JSON.parse(run(on, ['sessions', 'show', id]));
}

function rowFor(output, id) {
  const row = JSON.parse(output).find((entry) => entry.id === id);
  assert.ok(row, `got ${output}, want a row for ${id}`);
  return row;
}

function textRows(world, id) {
  return world.texts.map(({ args, output }) => {
    const line = output.split('\n').find((candidate) => candidate.includes(id));
    assert.ok(line, `got ${output} from rel ${args}, want a line for ${id}`);
    return { args, line };
  });
}

Given(`${prefix} a workstation in time zone {string}`, { timeout: 110000 }, function (timeZone) {
  this.startedAt = workstation(timeZone);
});

Given(`${prefix} a workstation with the remote host {string}`, { timeout: 110000 }, function (remoteName) {
  this.startedAt = workstation('UTC', remoteName);
});

Given(`${prefix} a session {string} whose transcript starts at {string}`, { timeout: 60000 }, function (id, startedAt) {
  addSession(this.startedAt.local, id, startedAt);
});

Given(`${prefix} a session {string} with no transcript`, { timeout: 60000 }, function (id) {
  addSession(this.startedAt.local, id);
});

Given(`${prefix} {string} has a session {string} whose transcript starts at {string}`, { timeout: 60000 }, function (remoteName, id, startedAt) {
  addSession(this.startedAt.remote, id, startedAt);
});

When(`${prefix} the workstation reads the sessions`, { timeout: 100000 }, function () {
  const { local } = this.startedAt;
  this.startedAt.texts = [[], ['--full'], ['--limit', '5']].map((flags) => {
    const args = ['sessions', 'list', ...flags];
    return { args: args.join(' '), output: run(local, args) };
  });
  this.startedAt.json = [[], ['--full']].map((flags) => run(local, ['sessions', 'list', '--json', ...flags]));
});

When(`${prefix} relajo_status on the workstation is asked for {string}`, { timeout: 100000 }, function (id) {
  const request = { jsonrpc: '2.0', id: 1, method: 'tools/call', params: { name: 'relajo_status', arguments: { id } } };
  this.startedAt.reply = run(this.startedAt.local, ['mcp'], `${JSON.stringify(request)}\n`).trim();
});

Then(`${prefix} every text listing shows {string} for {string}`, function (field, id) {
  for (const { args, line } of textRows(this.startedAt, id)) {
    assert.ok(line.split(/\s+/).includes(field), `got ${line} from rel ${args}, want ${field}`);
  }
});

Then(`${prefix} the JSON list and sessions show give {string} the started_at string {string}`, { timeout: 60000 }, function (id, want) {
  for (const output of this.startedAt.json) assert.strictEqual(rowFor(output, id).started_at, want);
  assert.strictEqual(show(this.startedAt.local, id).started_at, want);
});

Then(`${prefix} no listing or show output has started_at for {string}`, { timeout: 60000 }, function (id) {
  for (const { args, line } of textRows(this.startedAt, id)) {
    assert.ok(!line.includes('started_at'), `got ${line} from rel ${args}, want no started_at`);
  }
  for (const output of this.startedAt.json) assert.strictEqual(rowFor(output, id).started_at, undefined);
  assert.strictEqual(show(this.startedAt.local, id).started_at, undefined);
});

Then(`${prefix} sessions export keeps {string} started_at as the number {int}`, { timeout: 60000 }, function (id, want) {
  const output = run(this.startedAt.local, ['sessions', 'export', '--id', id]);
  assert.strictEqual(rowFor(output, id).started_at, want);
});

Then(`${prefix} sessions show on {string} gives {string} the started_at string {string}`, { timeout: 60000 }, function (remoteName, id, want) {
  assert.strictEqual(show(this.startedAt.remote, id).started_at, want);
});

Then(`${prefix} relajo_status describes {string} as a claude session`, function (id) {
  const reply = JSON.parse(this.startedAt.reply);
  assert.ok(reply.result && !reply.result.isError, `got ${this.startedAt.reply}, want a tool result`);
  const { text } = reply.result.content[0];
  assert.ok(text.startsWith(`session=${id} harness=claude `), `got ${text}, want session=${id} harness=claude`);
});
