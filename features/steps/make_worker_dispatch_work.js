const { Given, When, Then, Before, After, BeforeAll, AfterAll } = require('@cucumber/cucumber');
const assert = require('assert');
const fs = require('fs');
const os = require('os');
const path = require('path');
const { spawn, spawnSync } = require('child_process');

let buildDir;
let relBinary;

BeforeAll({ timeout: 600000 }, function () {
  buildDir = fs.mkdtempSync(path.join(os.tmpdir(), 'rel-dispatch-bin-'));
  relBinary = path.join(buildDir, 'rel');
  const built = spawnSync('go', ['build', '-o', relBinary, './cmd/rel'], { encoding: 'utf8' });
  assert.strictEqual(built.status, 0, built.stderr);
});

AfterAll(function () {
  fs.rmSync(buildDir, { recursive: true, force: true });
});

Before(function () {
  this.dispatch = {};
});

After(function () {
  if (this.dispatch.root) {
    fs.rmSync(this.dispatch.root, { recursive: true, force: true, maxRetries: 10, retryDelay: 200 });
  }
});

function script(world, name, body) {
  fs.writeFileSync(path.join(world.bin, name), `#!/bin/sh\n${body}\n`, { mode: 0o755 });
}

function writeConfig(world, extra = '') {
  const directory = path.join(world.home, '.config', 'relajo');
  fs.mkdirSync(directory, { recursive: true });
  fs.writeFileSync(path.join(directory, 'config.toml'),
    `db = "${world.db}"\n[tiers.cheap]\nharness = "claude"\nmodel = "stub-model"\n${extra}`);
}

function rel(world, args, env = world.env) {
  return spawnSync(relBinary, args, { cwd: world.work, env, encoding: 'utf8', input: '', timeout: 60000 });
}

function ok(result) {
  assert.strictEqual(result.status, 0, `${result.stdout}${result.stderr}`);
  return result.stdout;
}

function requests(calls) {
  return calls.map(([method, params], index) => JSON.stringify({ jsonrpc: '2.0', id: index + 1, method, params })).join('\n') + '\n';
}

function rpc(world, method, params, env = world.env) {
  const result = spawnSync(relBinary, ['mcp'], { cwd: world.work, env, encoding: 'utf8', input: requests([[method, params]]), timeout: 60000 });
  return JSON.parse(ok(result).trim()).result;
}

function tool(world, name, args, env) {
  const reply = rpc(world, 'tools/call', { name, arguments: args }, env);
  return { text: reply.content[0].text, isError: reply.isError };
}

function succeeds(reply) {
  assert.ok(!reply.isError, reply.text);
  return reply.text;
}

function sleep(milliseconds) {
  return new Promise((resolve) => setTimeout(resolve, milliseconds));
}

async function finished(world) {
  for (;;) {
    const line = ok(rel(world, ['job', 'list'])).split('\n').find((entry) => entry.startsWith(`${world.jobId}:`));
    if (line && /status=(finished|failed)/.test(line)) return line;
    await sleep(100);
  }
}

Given('a dispatch machine with a stub worker harness', function () {
  const world = this.dispatch;
  world.root = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), 'rel-dispatch-')));
  for (const name of ['home', 'work', 'bin', 'other']) {
    world[name] = path.join(world.root, name);
    fs.mkdirSync(world[name]);
  }
  world.db = path.join(world.root, 'relajo.db');
  world.ranIn = path.join(world.root, 'ran-in');
  script(world, 'claude', `pwd -P > "${world.ranIn}"\necho '{"type":"result","result":"stub-worker-answer"}'`);
  script(world, 'launchctl', 'exit 0');
  script(world, 'systemctl', 'exit 0');
  script(world, 'loginctl', 'exit 0');
  world.env = { HOME: world.home, PATH: `${world.bin}:/usr/bin:/bin` };
  writeConfig(world);
});

Given('the worker takes two seconds', function () {
  const world = this.dispatch;
  script(world, 'claude', `sleep 2\npwd -P > "${world.ranIn}"\necho '{"type":"result","result":"stub-worker-answer"}'`);
});

function serviceFile(home) {
  return process.platform === 'darwin'
    ? path.join(home, 'Library', 'LaunchAgents', 'com.kogenworks.relajo.plist')
    : path.join(home, '.config', 'systemd', 'user', 'relajo.service');
}

When('the dispatch user previews setup', function () {
  const world = this.dispatch;
  world.preview = ok(rel(world, ['init', '--dry-run']));
});

Then('the preview reports the background service definition and writes nothing', function () {
  const world = this.dispatch;
  assert.ok(world.preview.includes(serviceFile(world.home)) && /serve/.test(world.preview), world.preview);
  assert.ok(!fs.existsSync(serviceFile(world.home)), 'dry run wrote the service definition');
});

When('the dispatch user runs setup twice', function () {
  const world = this.dispatch;
  ok(rel(world, ['init']));
  world.first = fs.readFileSync(serviceFile(world.home), 'utf8');
  ok(rel(world, ['init']));
});

Then('one keep-alive service definition for the rel binary is written and left unchanged', function () {
  const world = this.dispatch;
  const file = serviceFile(world.home);
  assert.strictEqual(fs.readFileSync(file, 'utf8'), world.first);
  assert.deepStrictEqual(fs.readdirSync(path.dirname(file)), [path.basename(file)]);
  assert.ok(world.first.includes(relBinary) && world.first.includes('serve'), world.first);
  if (process.platform === 'darwin') {
    assert.ok(/<key>KeepAlive<\/key>\s*<true\/>/.test(world.first), world.first);
    const lint = spawnSync('plutil', ['-lint', file], { encoding: 'utf8' });
    assert.strictEqual(lint.status, 0, lint.stdout);
  } else {
    assert.ok(world.first.includes('Restart=always'), world.first);
  }
});

When('the dispatch user runs setup without a service on another home', function () {
  const world = this.dispatch;
  ok(rel(world, ['init', '--no-service'], { ...world.env, HOME: world.other }));
});

Then('no service definition is written there', function () {
  assert.ok(!fs.existsSync(serviceFile(this.dispatch.other)), 'service definition written despite --no-service');
});

When('the dispatch agent spawns a worker and is killed with its process group', async function () {
  const world = this.dispatch;
  const server = spawn(relBinary, ['mcp'], { cwd: world.work, env: world.env, detached: true, stdio: ['pipe', 'pipe', 'inherit'] });
  server.stdin.write(requests([['tools/call', { name: 'relajo_spawn', arguments: { task: 'do the work' } }]]));
  const reply = await new Promise((resolve) => server.stdout.once('data', (data) => resolve(JSON.parse(String(data)))));
  assert.ok(!reply.result.isError, reply.result.content[0].text);
  world.jobId = reply.result.content[0].text.split('\n')[0];
  await sleep(500);
  const exited = new Promise((resolve) => server.once('exit', resolve));
  process.kill(-server.pid, 'SIGKILL');
  await exited;
});

Then('the job finishes and records the worker output', { timeout: 30000 }, async function () {
  const line = await finished(this.dispatch);
  assert.ok(line.includes('status=finished') && line.includes('stub-worker-answer'), line);
});

When('the dispatch agent spawns a worker in another directory', { timeout: 30000 }, async function () {
  const world = this.dispatch;
  world.jobId = succeeds(tool(world, 'relajo_spawn', { task: 'where', cwd: world.other })).split('\n')[0];
  await finished(world);
});

Then('the worker ran in that directory', function () {
  const world = this.dispatch;
  assert.strictEqual(fs.readFileSync(world.ranIn, 'utf8').trim(), world.other);
});

When('the dispatch agent spawns a worker with an unknown argument', function () {
  this.dispatch.reply = tool(this.dispatch, 'relajo_spawn', { task: 'x', colour: 'red' });
});

Then('the reply is a plain unknown argument error', function () {
  const { text, isError } = this.dispatch.reply;
  assert.ok(isError && /unknown argument "colour"/.test(text) && !/bypass|permission/i.test(text), text);
});

When('the dispatch user starts a background session in another directory', function () {
  const world = this.dispatch;
  const out = ok(rel(world, ['sessions', 'start', 'claude', '--background', '--tier', 'cheap', '--cwd', world.other, '--', 'do the work']));
  world.jobId = out.trim().split('\n')[0];
});

Then('the tool list has the four described tools with input schemas', function () {
  const { tools } = rpc(this.dispatch, 'tools/list', {});
  assert.deepStrictEqual(tools.map((entry) => entry.name).sort(), ['relajo_message', 'relajo_sessions', 'relajo_spawn', 'relajo_status', 'relajo_stop']);
  for (const entry of tools) {
    assert.ok(/cheap/.test(entry.description) && /synchronous/i.test(entry.description) && /returns/i.test(entry.description), entry.description);
    assert.strictEqual(entry.inputSchema.type, 'object');
    for (const name of entry.inputSchema.required) assert.ok(entry.inputSchema.properties[name], `${entry.name}: ${name}`);
  }
  const spawnTool = tools.find((entry) => entry.name === 'relajo_spawn');
  for (const name of ['task', 'tier', 'cwd', 'capability']) assert.ok(spawnTool.inputSchema.properties[name], name);
});

When('the dispatch agent spawns a worker and waits for it', { timeout: 30000 }, async function () {
  const world = this.dispatch;
  world.jobId = succeeds(tool(world, 'relajo_spawn', { task: 'summarise the ledger' })).split('\n')[0];
  await finished(world);
});

Then('the status tool reports the job, its session and its output', function () {
  const world = this.dispatch;
  const text = succeeds(tool(world, 'relajo_status', { id: world.jobId }));
  for (const wanted of ['status=finished', 'stub-worker-answer', 'last_action=']) assert.ok(text.includes(wanted), text);
  world.sessionId = /session=(\S+)/.exec(text)[1];
  const bySession = succeeds(tool(world, 'relajo_status', { id: world.sessionId }));
  assert.ok(bySession.includes(world.jobId) && bySession.includes('stub-worker-answer'), bySession);
});

Then('the sessions tool lists and searches the worker session', function () {
  const world = this.dispatch;
  for (const args of [{}, { query: 'ledger' }]) {
    const text = succeeds(tool(world, 'relajo_sessions', args));
    assert.ok(text.includes(world.sessionId), text);
  }
});

Then('the message tool queues a message for the worker session', function () {
  const world = this.dispatch;
  const id = succeeds(tool(world, 'relajo_message', { session: world.sessionId, message: 'check the totals' })).split('\n')[0];
  const listed = ok(rel(world, ['message', 'list', '--session', world.sessionId]));
  assert.ok(listed.includes(id) && listed.includes('check the totals'), listed);
});

Given('a configured remote host offering a capability behind a transport stub', function () {
  const world = this.dispatch;
  world.sshLog = path.join(world.root, 'ssh.log');
  script(world, 'ssh', `printf '%s\\n' "$*" >> "${world.sshLog}"\necho job-remote-7`);
  writeConfig(world, '[hosts.mini]\nssh = "bot@mini"\ncapabilities = ["browser"]\n');
});

When('the dispatch agent spawns a worker needing that capability', function () {
  const world = this.dispatch;
  world.reply = tool(world, 'relajo_spawn', { task: 'take a screenshot', capability: 'browser' });
});

Then('the job is dispatched to the remote host', function () {
  const world = this.dispatch;
  assert.strictEqual(succeeds(world.reply), 'job-remote-7');
  const calls = fs.readFileSync(world.sshLog, 'utf8');
  assert.ok(calls.startsWith('bot@mini ') && calls.includes('job add --capability browser'), calls);
  assert.ok(!fs.existsSync(world.ranIn), 'the worker ran locally');
});

Then('bypass requests are still refused', function () {
  const world = this.dispatch;
  const argument = tool(world, 'relajo_spawn', { task: 'x', permission_mode: 'bypassPermissions' });
  assert.ok(argument.isError && argument.text.includes('allow_bypass'), argument.text);
  const variable = tool(world, 'relajo_spawn', { task: 'x' }, { ...world.env, RELAJO_ALLOW_BYPASS: '1' });
  assert.ok(variable.isError && variable.text.includes('RELAJO_ALLOW_BYPASS'), variable.text);
  const flag = rel(world, ['sessions', 'start', 'claude', '--background', '--dangerously-skip-permissions', '--', 'x']);
  assert.ok(flag.status !== 0 && `${flag.stdout}${flag.stderr}`.includes('allow_bypass'), flag.stdout);
});
