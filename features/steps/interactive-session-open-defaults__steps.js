const { Given, When, Then, After } = require('@cucumber/cucumber');
const assert = require('assert');
const fs = require('fs');
const os = require('os');
const path = require('path');
const { spawnSync } = require('child_process');

const prefix = 'interactive-session-open-defaults: ';

After(function () {
  if (this.openDefaults) fs.rmSync(this.openDefaults.root, { recursive: true, force: true });
});

Given(`${prefix}a machine with stub harness binaries`, { timeout: 115000 }, function () {
  const root = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), 'rel-open-defaults-')));
  const world = { root, rel: path.join(root, 'rel'), db: path.join(root, 'relajo.db'), record: path.join(root, 'harness.json') };
  this.openDefaults = world;
  const built = spawnSync('go', ['build', '-o', world.rel, './cmd/rel'], { encoding: 'utf8' });
  assert.strictEqual(built.status, 0, built.stderr);
  for (const name of ['home', 'work', 'bin']) {
    world[name] = path.join(root, name);
    fs.mkdirSync(world[name]);
  }
  const stub = `#!${process.execPath}
require('fs').writeFileSync(${JSON.stringify(world.record)}, JSON.stringify({ args: process.argv.slice(2), env: process.env }));
`;
  for (const harness of ['claude', 'codex', 'agy']) fs.writeFileSync(path.join(world.bin, harness), stub, { mode: 0o755 });
  const inherited = Object.entries(process.env).filter(([key]) => !key.startsWith('RELAJO_') && !key.startsWith('CLAUDE'));
  world.env = { ...Object.fromEntries(inherited), HOME: world.home, PATH: `${world.bin}${path.delimiter}${process.env.PATH}` };
});

function run(world, args) {
  const result = spawnSync(world.rel, ['--db', world.db, ...args], { cwd: world.work, env: world.env, encoding: 'utf8', input: '', timeout: 30000 });
  return { status: result.status, output: `${result.stdout}${result.stderr}` };
}

function preview(world, args) {
  const result = run(world, ['sessions', 'open', ...args, '--print']);
  assert.strictEqual(result.status, 0, result.output);
  return result.output.trim();
}

When(`${prefix}the user opens a {string} session without a mode`, { timeout: 40000 }, function (harness) {
  this.openDefaults.result = run(this.openDefaults, ['sessions', 'open', harness]);
});

Then(`${prefix}the stub {string} harness ran interactively as {string}`, function (harness, role) {
  const { result, record } = this.openDefaults;
  assert.strictEqual(result.status, 0, result.output);
  const ran = JSON.parse(fs.readFileSync(record, 'utf8'));
  assert.strictEqual(ran.env.RELAJO_ROLE, role);
  assert.ok(ran.args.includes('--session-id') && !ran.args.includes('--print'), `got ${ran.args.join(' ')}, want an interactive ${harness} session`);
});

Then(`${prefix}a preview without a mode for {string} is an orchestrator with subagents disabled`, { timeout: 40000 }, function (harness) {
  const shown = preview(this.openDefaults, [harness]);
  assert.ok(shown.startsWith('RELAJO_ROLE=orchestrator '), `got ${shown}, want an orchestrator`);
  assert.ok(shown.includes('features.multi_agent=false'), `got ${shown}, want subagents disabled`);
});

Then(`${prefix}an explicit direct preview for {string} stays direct`, { timeout: 40000 }, function (harness) {
  const shown = preview(this.openDefaults, [harness, '--mode', 'direct']);
  assert.ok(shown.startsWith('RELAJO_ROLE=direct '), `got ${shown}, want direct`);
  assert.ok(!shown.includes('features.multi_agent=false'), `got ${shown}, want subagents enabled`);
});

When(`${prefix}the user starts a {string} session without a prompt`, { timeout: 40000 }, function (harness) {
  this.openDefaults.result = run(this.openDefaults, ['sessions', 'start', harness]);
});

Then(`${prefix}it fails pointing to {string}`, function (command) {
  const { result } = this.openDefaults;
  assert.notStrictEqual(result.status, 0, result.output);
  assert.ok(result.output.includes(command), `got ${result.output}, want ${command}`);
});

Then(`${prefix}no harness ran`, function () {
  assert.ok(!fs.existsSync(this.openDefaults.record), 'a harness ran');
});

When(`${prefix}the user reads the top-level help`, { timeout: 40000 }, function () {
  this.openDefaults.result = run(this.openDefaults, ['--help']);
});

Then(`${prefix}the quickstart section shows {string}`, function (command) {
  const { result } = this.openDefaults;
  assert.strictEqual(result.status, 0, result.output);
  const section = result.output.split('Quickstart:')[1];
  assert.ok(section, `got ${result.output}, want a quickstart`);
  const quickstart = section.split('\nUsage:')[0];
  assert.ok(quickstart.includes(command), `got quickstart ${quickstart}, want ${command}`);
});
