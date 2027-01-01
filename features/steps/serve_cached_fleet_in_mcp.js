const { Given, When, Then, After } = require('@cucumber/cucumber');
const assert = require('assert');
const fs = require('fs');
const os = require('os');
const path = require('path');
const { spawnSync } = require('child_process');

After(function () {
  if (this.mcpCachedFleet) fs.rmSync(this.mcpCachedFleet.root, { recursive: true, force: true });
});

function run(world, command, args, input = '') {
  const result = spawnSync(command, args, { cwd: world.root, env: world.env, encoding: 'utf8', input, timeout: 60000 });
  assert.strictEqual(result.status, 0, `${args.join(' ')}: ${result.error ?? ''}${result.stdout}${result.stderr}`);
  return result.stdout;
}

function remoteReports(world, limit) {
  const reply = JSON.stringify({
    type: 'host',
    name: 'farbox',
    location: 'remote',
    reachable: true,
    capabilities: [{ name: 'ollama', used: 0, max: limit }],
  });
  fs.writeFileSync(path.join(world.bin, 'ssh'), `#!/bin/sh\ntouch '${world.marker}'\necho '${reply}'\n`, { mode: 0o755 });
}

Given('an MCP fleet whose remote host was last probed with {int} ollama slots', { timeout: 600000 }, function (limit) {
  const root = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), 'rel-mcp-cached-fleet-')));
  const home = path.join(root, 'home');
  const bin = path.join(root, 'bin');
  const world = {
    root,
    bin,
    rel: path.join(bin, 'rel'),
    marker: path.join(root, 'ssh.ran'),
    env: { HOME: home, PATH: `${bin}:/usr/bin:/bin` },
  };
  this.mcpCachedFleet = world;
  fs.mkdirSync(path.join(home, '.config', 'relajo'), { recursive: true });
  fs.mkdirSync(bin);
  fs.writeFileSync(path.join(home, '.config', 'relajo', 'config.toml'), [
    `db = "${path.join(root, 'relajo.db')}"`,
    '[hosts.farbox]',
    'ssh = "bot@farbox"',
    'capabilities = ["ollama"]',
    '',
  ].join('\n'));
  const built = spawnSync('go', ['build', '-o', world.rel, './cmd/rel'], { encoding: 'utf8' });
  assert.strictEqual(built.status, 0, built.stderr);
  remoteReports(world, limit);
  run(world, world.rel, ['fleet', '--refresh']);
  assert.ok(fs.existsSync(world.marker), 'seeding probe did not use ssh');
  fs.rmSync(world.marker);
});

Given('the MCP fleet remote host now has {int} ollama slots', function (limit) {
  remoteReports(this.mcpCachedFleet, limit);
});

function callFleet(world, args) {
  const call = { jsonrpc: '2.0', id: 1, method: 'tools/call', params: { name: 'relajo_fleet', arguments: args } };
  const reply = JSON.parse(run(world, world.rel, ['mcp'], `${JSON.stringify(call)}\n`).trim());
  assert.ok(reply.result && !reply.result.isError, JSON.stringify(reply));
  world.text = reply.result.content[0].text;
}

When('an agent calls relajo_fleet with no arguments', { timeout: 90000 }, function () {
  callFleet(this.mcpCachedFleet, {});
});

When('an agent calls relajo_fleet with refresh true', { timeout: 90000 }, function () {
  callFleet(this.mcpCachedFleet, { refresh: true });
});

Then('the MCP fleet call did not invoke SSH', function () {
  assert.strictEqual(fs.existsSync(this.mcpCachedFleet.marker), false, 'got an ssh invocation, want none');
});

Then('the MCP fleet call invoked SSH', function () {
  assert.strictEqual(fs.existsSync(this.mcpCachedFleet.marker), true, 'got no ssh invocation, want one');
});

Then('the MCP fleet text shows the remote host with {int} ollama slots', function (limit) {
  const { text } = this.mcpCachedFleet;
  assert.ok(text.includes('farbox remote reachable'), `got ${text}, want farbox remote reachable`);
  assert.ok(text.includes(`capability ollama used=0 max=${limit}`), `got ${text}, want ollama max=${limit}`);
});
