const { Given, When, Then, BeforeAll, AfterAll, After } = require('@cucumber/cucumber');
const assert = require('assert');
const crypto = require('crypto');
const fs = require('fs');
const os = require('os');
const path = require('path');
const { spawn, spawnSync } = require('child_process');

let buildDir;
let relBinary;

BeforeAll({ timeout: 600000 }, function () {
  buildDir = fs.mkdtempSync(path.join(os.tmpdir(), 'rel-route-bin-'));
  relBinary = path.join(buildDir, 'rel');
  const built = spawnSync('go', ['build', '-o', relBinary, './cmd/rel'], { encoding: 'utf8' });
  assert.strictEqual(built.status, 0, built.stderr);
});

AfterAll(function () {
  fs.rmSync(buildDir, { recursive: true, force: true });
});

After(function () {
  if (!this.routeSync) return;
  for (const socket of sockets(this.routeSync)) fs.rmSync(socket, { force: true });
  fs.rmSync(this.routeSync.root, { recursive: true, force: true, maxRetries: 10, retryDelay: 200 });
});

function script(directory, name, body) {
  fs.writeFileSync(path.join(directory, name), `#!/bin/sh\n${body}\n`, { mode: 0o755 });
}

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

function read(file) {
  return fs.existsSync(file) ? fs.readFileSync(file, 'utf8') : '';
}

function calls(world) {
  return read(world.sshLog).split('\n').filter(Boolean);
}

function sockets(world) {
  return read(world.socketLog).split('\n').filter(Boolean);
}

function writeTranscript(on, id) {
  const transcript = path.join(on.dir, `${id}.jsonl`);
  const entry = { type: 'user', timestamp: new Date().toISOString(), message: { content: `repair ${id}` } };
  fs.writeFileSync(transcript, `${JSON.stringify(entry)}\n`);
  return transcript;
}

function addSession(on) {
  const id = crypto.randomUUID();
  ok(on, ['sessions', 'add', writeTranscript(on, id), '--harness', 'claude', '--id', id]);
  return id;
}

function installSSH(world) {
  const branches = Object.entries(world.peers).map(([name, peer]) =>
    `  bot@${name}) [ -e "${peer.dir}/down" ] && { echo "connection refused" >&2; exit 255; }; cd "${peer.dir}" && HOME="${peer.home}" PATH="${peer.env.PATH}" exec sh -c "$*" ;;`);
  script(world.local.bin, 'ssh', [
    `printf '%s\\n' "$*" >> "${world.sshLog}"`,
    'control=""; operation=""',
    'while :; do',
    '  case "$1" in',
    '    -o) case "$2" in ControlPath=*) control=${2#ControlPath=} ;; esac; shift 2 ;;',
    '    -O) operation=$2; shift 2 ;;',
    '    *) break ;;',
    '  esac',
    'done',
    'destination=$1; shift',
    `socket=""; [ -n "$control" ] && socket="\${control%\\%C}${world.tag}-$destination"`,
    'case "$operation" in',
    '  check) [ -e "$socket" ]; exit $? ;;',
    '  stop|exit) rm -f "$socket"; exit 0 ;;',
    'esac',
    `[ -n "$socket" ] && { : > "$socket"; printf '%s\\n' "$socket" >> "${world.socketLog}"; }`,
    'case "$destination" in',
    ...branches,
    '  *) exit 255 ;;',
    'esac',
  ].join('\n'));
}

function setUp(world, peerNames, localConfig = '', peerConfig = '') {
  const root = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), 'rel-route-')));
  const state = { root, peers: {}, sshLog: path.join(root, 'ssh.log'), socketLog: path.join(root, 'sockets.log'), tag: path.basename(root) };
  const hosts = peerNames.map((name) => `[hosts.${name}]\nssh = "bot@${name}"\n${name === 'beta' ? 'capabilities = ["browser"]\n' : ''}`).join('');
  state.local = machine(root, 'local', localConfig + hosts);
  for (const name of peerNames) state.peers[name] = machine(root, name, peerConfig);
  installSSH(state);
  world.routeSync = state;
  return state;
}

Given('a routing setup where the peer {string} owns a session', function (owner) {
  const world = setUp(this, ['alpha', owner]);
  world.owner = world.peers[owner];
  world.sessionId = addSession(world.owner);
});

When('the local machine inspects that session several times', function () {
  const { local, sessionId } = this.routeSync;
  ok(local, ['check', sessionId]);
  ok(local, ['check', sessionId]);
  ok(local, ['sessions', 'show', sessionId]);
});

Then('every ssh call asked for the same bounded multiplexed connection', function () {
  const made = calls(this.routeSync);
  assert.ok(made.length >= 4, `got ${made}, want several ssh calls`);
  const paths = new Set();
  for (const call of made) {
    assert.match(call, /-o ControlMaster=auto /, `got ${call}, want multiplexing`);
    assert.match(call, /-o ControlPersist=[1-9]\d* /, `got ${call}, want a bounded persist`);
    paths.add(call.match(/ControlPath=(\S+)/)[1]);
  }
  assert.strictEqual(paths.size, 1, `got control paths ${[...paths]}, want one`);
  assert.ok(sockets(this.routeSync).some((socket) => fs.existsSync(socket)), 'got no control socket, want one to clean up');
});

Then('stopping the local rel service leaves no control socket behind', { timeout: 60000 }, async function () {
  const world = this.routeSync;
  const service = spawn(relBinary, ['serve'], { cwd: world.local.dir, env: world.local.env, stdio: 'ignore' });
  const exited = new Promise((resolve) => service.on('exit', resolve));
  await new Promise((resolve) => setTimeout(resolve, 1500));
  service.kill('SIGTERM');
  assert.strictEqual(await exited, 0, 'got a failing service exit, want 0');
  const left = sockets(world).filter((socket) => fs.existsSync(socket));
  assert.deepStrictEqual(left, [], `got sockets ${left}, want none`);
});

function exported(on, ...flags) {
  return JSON.parse(ok(on, ['sessions', 'export', ...flags]));
}

function ids(rows) {
  return rows.map((row) => row.id).sort();
}

function nextSecond() {
  return new Promise((resolve) => setTimeout(resolve, 1100));
}

Then('export since a time returns no rows until something changes, then only the changed rows', async function () {
  const world = this.routeSync;
  const { owner, sessionId } = world;
  const first = exported(owner)[0].updated_at;
  assert.deepStrictEqual(ids(exported(owner, '--since', String(first))), [sessionId]);
  await nextSecond();
  const mark = new Date(Math.floor(Date.now() / 1000) * 1000).toISOString().replace('.000Z', 'Z');
  assert.deepStrictEqual(exported(owner, '--since', mark), []);
  world.added = addSession(owner);
  assert.deepStrictEqual(ids(exported(owner, '--since', mark)), [world.added]);
});

Then('full export still returns every session', function () {
  const { owner, sessionId, added } = this.routeSync;
  assert.deepStrictEqual(ids(exported(owner)), [sessionId, added].sort());
});

Then('a repeated sync with the peer {string} transfers only newer rows', async function (name) {
  const world = this.routeSync;
  const { local, owner, sessionId, added } = world;
  assert.match(ok(local, ['sessions', 'sync', name, '--pull']), /pulled=2/);
  await nextSecond();
  const latest = addSession(owner);
  assert.match(ok(local, ['sessions', 'sync', name]), /pulled=2/);
  assert.ok(calls(world).some((call) => /sessions.*export.*--since/.test(call)), `got ${calls(world)}, want an incremental export`);
  assert.deepStrictEqual(ids(exported(local)), [sessionId, added, latest].sort());
  await nextSecond();
  const mark = String(Math.floor(Date.now() / 1000));
  ok(local, ['sessions', 'sync', name]);
  assert.deepStrictEqual(exported(owner, '--since', mark), []);
});

function probes(list) {
  return list.filter((call) => / export --id /.test(call));
}

When('the local machine checks that unknown session and then messages and shows it', function () {
  const world = this.routeSync;
  assert.match(ok(world.local, ['check', world.sessionId]), /state=/);
  world.firstCalls = calls(world).length;
  ok(world.local, ['message', 'send', world.sessionId, 'routed hello']);
  ok(world.local, ['sessions', 'show', world.sessionId]);
  assert.ok(ok(world.owner, ['message', 'list', '--session', world.sessionId]).includes('routed hello'), 'got no message on the owner, want it');
});

Then('only the first lookup probed the peers', function () {
  const world = this.routeSync;
  const made = calls(world);
  assert.strictEqual(probes(made.slice(0, world.firstCalls)).length, 2, `got ${made}, want one probe of each peer`);
  const later = made.slice(world.firstCalls);
  assert.ok(later.length >= 2 && probes(later).length === 0, `got ${later}, want no further probes`);
  assert.ok(!later.some((call) => call.includes('bot@alpha')), `got ${later}, want calls only to the owner`);
});

Then('a session that exists nowhere is reported as not found', function () {
  const result = rel(this.routeSync.local, ['check', crypto.randomUUID()]);
  assert.notStrictEqual(result.status, 0, result.stdout);
  assert.match(result.stdout, /not found on this machine or any configured host/);
});

Then('with an unreachable peer a missing session is reported as unreachable', function () {
  const world = this.routeSync;
  fs.writeFileSync(path.join(world.peers.alpha.dir, 'down'), '');
  const result = rel(world.local, ['message', 'send', crypto.randomUUID(), 'anyone']);
  assert.notStrictEqual(result.status, 0, result.stdout);
  assert.match(result.stdout, /not found on any reachable host.*host "alpha" unreachable/s);
});

Given('a routing setup with a worker harness on the peer {string} that makes up its own session id', function (name) {
  const world = setUp(this, [name], '[tiers.cheap]\nharness = "agy"\nmodel = "stub-model"\n');
  world.owner = world.peers[name];
  world.hostName = name;
  world.sessionId = crypto.randomUUID();
  const transcript = writeTranscript(world.owner, world.sessionId);
  const input = JSON.stringify({ conversationId: world.sessionId, transcriptPath: transcript });
  script(world.owner.bin, 'agy', `printf '%s' '${input}' | rel hook run pre-invocation >/dev/null\necho done`);
  ok(world.owner, ['capability', 'add', 'browser', '--max', '1']);
});

When('a worker is dispatched to {string} and runs there', { timeout: 90000 }, function (name) {
  const world = this.routeSync;
  world.jobId = ok(world.local, ['sessions', 'start', 'agy', '--background', '--capability', 'browser', '--model', 'stub-model', '--', 'do the work']).split('\n')[0].trim();
  ok(world.peers[name], ['job', 'run', world.jobId]);
});

function jobLine(on, jobId) {
  return ok(on, ['job', 'list']).split('\n').find((line) => line.startsWith(`${jobId}:`)) || '';
}

Then('the job status of {string} shows the session id linked to the job', function (name) {
  const world = this.routeSync;
  const line = jobLine(world.peers[name], world.jobId);
  assert.ok(line.includes('status=finished') && line.includes(`session_id=${world.sessionId}`), `got ${line}, want session_id=${world.sessionId}`);
});

Then('checking and messaging by job id or session id reach {string}', function (name) {
  const world = this.routeSync;
  for (const [label, target] of [['job', world.jobId], ['session', world.sessionId]]) {
    assert.match(ok(world.local, ['check', target]), new RegExp(`${world.sessionId}.*state=`));
    ok(world.local, ['message', 'send', target, `by ${label}`]);
    const inbox = ok(world.peers[name], ['message', 'list', '--session', world.sessionId]);
    assert.ok(inbox.includes(`by ${label}`), `got ${inbox}, want the message sent by ${label} id`);
  }
});

Then('the status tool on the local machine reports the linked session id', function () {
  const world = this.routeSync;
  const request = { jsonrpc: '2.0', id: 1, method: 'tools/call', params: { name: 'relajo_status', arguments: { id: world.jobId } } };
  const reply = JSON.parse(ok(world.local, ['mcp'], `${JSON.stringify(request)}\n`).trim()).result;
  assert.ok(!reply.isError, reply.content[0].text);
  const text = reply.content[0].text;
  assert.ok(text.includes(`session=${world.sessionId}`) && text.includes(`session_id=${world.sessionId}`) && text.includes(`host=${world.hostName}`), `got ${text}, want the linked session`);
});
