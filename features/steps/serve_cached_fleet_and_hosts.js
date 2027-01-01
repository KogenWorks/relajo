const { Given, When, Then, After, BeforeAll, AfterAll } = require('@cucumber/cucumber');
const assert = require('assert');
const fs = require('fs');
const os = require('os');
const path = require('path');
const { spawnSync } = require('child_process');

let cachedFleetBuildDir;
let cachedFleetBinary;

BeforeAll({ timeout: 600000 }, function () {
  cachedFleetBuildDir = fs.mkdtempSync(path.join(os.tmpdir(), 'rel-cached-fleet-bin-'));
  cachedFleetBinary = path.join(cachedFleetBuildDir, 'rel');
  const built = spawnSync('go', ['build', '-o', cachedFleetBinary, './cmd/rel'], { encoding: 'utf8' });
  assert.strictEqual(built.status, 0, built.stderr);
});

AfterAll(function () {
  fs.rmSync(cachedFleetBuildDir, { recursive: true, force: true });
});

After(function () {
  if (this.cachedFleet) {
    fs.rmSync(this.cachedFleet.root, { recursive: true, force: true });
  }
});

function cachedFleetState(world) {
  if (!world.cachedFleet) {
    const root = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), 'rel-cached-fleet-')));
    const home = path.join(root, 'home');
    const bin = path.join(root, 'bin');
    fs.mkdirSync(path.join(home, '.config', 'relajo'), { recursive: true });
    fs.mkdirSync(bin, { recursive: true });
    const marker = path.join(root, 'ssh.ran');
    world.cachedFleet = {
      root,
      home,
      bin,
      db: path.join(root, 'relajo.db'),
      marker,
      env: { HOME: home, PATH: `${bin}:/usr/bin:/bin` },
      outputs: {},
      output: '',
    };
  }
  return world.cachedFleet;
}

function runCachedFleetRel(state, args) {
  const result = spawnSync(cachedFleetBinary, ['--db', state.db, ...args], {
    cwd: state.root,
    env: state.env,
    encoding: 'utf8',
    timeout: 30000,
  });
  assert.strictEqual(result.status, 0, `rel ${args.join(' ')}: ${result.error ?? ''}${result.stdout}${result.stderr}`);
  return result.stdout;
}

Given('a cached-fleet remote host {string} with capability {string} limit {int}', function (host, capability, limit) {
  const state = cachedFleetState(this);
  const reply = JSON.stringify({
    type: 'host',
    name: host,
    location: 'remote',
    reachable: true,
    capabilities: [{ name: capability, used: 0, max: limit }],
  });
  fs.writeFileSync(
    path.join(state.bin, 'ssh'),
    `#!/bin/sh\ntouch '${state.marker}'\necho '${reply}'\n`,
    { mode: 0o755 },
  );
  const config = `[hosts.${host}]\nssh = "bot@${host}"\ncapabilities = ["${capability}"]\n[hosts.${host}.capability_limits]\n${capability} = ${limit}\n`;
  fs.writeFileSync(path.join(state.home, '.config', 'relajo', 'config.toml'), config);
});

Given('a cached-fleet snapshot for {string} has been stored', function (_host) {
  const state = cachedFleetState(this);
  runCachedFleetRel(state, ['fleet', '--refresh']);
  fs.rmSync(state.marker, { force: true });
});

When('I run cached-fleet read commands without refresh', function () {
  const state = cachedFleetState(this);
  fs.rmSync(state.marker, { force: true });
  state.outputs.fleet = runCachedFleetRel(state, ['fleet']);
  state.outputs.hostList = runCachedFleetRel(state, ['host', 'list']);
  state.outputs.capabilityList = runCachedFleetRel(state, ['capability', 'list']);
});

Then('no cached-fleet SSH connection was opened', function () {
  const state = cachedFleetState(this);
  assert.strictEqual(fs.existsSync(state.marker), false, 'expected no SSH connection');
});

Then('all cached-fleet read outputs include {string} and {string}', function (host, capability) {
  const state = cachedFleetState(this);
  for (const [name, out] of Object.entries(state.outputs)) {
    assert.ok(out.includes(host), `${name} missing ${host}: ${out}`);
    assert.ok(out.includes(capability), `${name} missing ${capability}: ${out}`);
  }
});

When('I run cached-fleet {string} with {string}', function (command, flag) {
  const state = cachedFleetState(this);
  fs.rmSync(state.marker, { force: true });
  state.output = runCachedFleetRel(state, [...command.split(' '), flag]);
});

Then('a cached-fleet SSH connection was opened', function () {
  const state = cachedFleetState(this);
  assert.strictEqual(fs.existsSync(state.marker), true, 'expected SSH connection to be opened');
});

Then('the cached-fleet output shows {string}', function (fragment) {
  const state = cachedFleetState(this);
  assert.ok(state.output.includes(fragment), `got ${state.output}, want ${fragment}`);
});
