const { Given, When, Then, After } = require('@cucumber/cucumber');
const assert = require('assert');
const fs = require('fs');
const os = require('os');
const path = require('path');
const { spawnSync } = require('child_process');

const prefix = 'rename-service-label-dev-kogen-relajo: ';
const oldDefinition = 'old definition\n';

After(function () {
  if (this.rename) fs.rmSync(this.rename.root, { recursive: true, force: true, maxRetries: 10, retryDelay: 200 });
});

function agent(world, name) {
  return path.join(world.home, 'Library', 'LaunchAgents', name);
}

function setUp(world, label) {
  const root = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), 'rel-label-')));
  world.rename = { root, home: path.join(root, 'home'), bin: path.join(root, 'bin'), log: path.join(root, 'bin', 'calls'), label };
  const state = world.rename;
  fs.mkdirSync(path.join(state.home, 'Library', 'LaunchAgents'), { recursive: true });
  fs.mkdirSync(state.bin);
  fs.writeFileSync(agent(state, `${label}.plist`), oldDefinition);
  return state;
}

function build(binary, source, ...flags) {
  const built = spawnSync('go', ['build', ...flags, '-o', binary, source], { encoding: 'utf8' });
  assert.strictEqual(built.status, 0, built.stderr);
  return binary;
}

function succeed(result) {
  assert.strictEqual(result.status, 0, `${result.stdout}${result.stderr}`);
  return result.stdout;
}

function setUpRel(state, ...flags) {
  build(path.join(state.bin, 'launchctl'), './features/steps/rename-service-label-dev-kogen-relajo__driver');
  state.rel = build(path.join(state.root, 'rel'), './cmd/rel', ...flags);
}

Given(prefix + 'an account home with a loaded {string} LaunchAgent', { timeout: 115000 }, function (label) {
  const state = setUp(this, label);
  fs.writeFileSync(path.join(state.bin, 'loaded'), label);
  setUpRel(state, '-tags', 'osusergo');
});

Given(prefix + 'a setup home with an old {string} LaunchAgent file', { timeout: 115000 }, function (label) {
  setUpRel(setUp(this, label));
});

When(prefix + 'the user runs {string}', { timeout: 90000 }, function (command) {
  const state = this.rename;
  const env = { HOME: state.home, USER: 'rel', PATH: `${state.bin}:/usr/bin:/bin` };
  state.output = succeed(spawnSync(state.rel, command.split(' ').slice(1), { cwd: state.root, env, encoding: 'utf8', input: '', timeout: 80000 }));
});

Then(prefix + 'the {string} service is booted out before {string} is bootstrapped', function (label, plist) {
  const state = this.rename;
  const domain = `gui/${process.getuid()}`;
  const calls = fs.existsSync(state.log) ? fs.readFileSync(state.log, 'utf8').trim().split('\n') : [];
  const targets = [`bootout ${domain}/${label}`, `bootout ${domain} ${agent(state, `${label}.plist`)}`];
  const bootout = calls.findIndex((call) => targets.includes(call));
  const bootstrap = calls.indexOf(`bootstrap ${domain} ${agent(state, plist)}`);
  assert.ok(bootout >= 0 && bootstrap > bootout, `${JSON.stringify(calls)}\n${state.output}`);
});

Then(prefix + 'the {string} LaunchAgent file is gone', function (name) {
  assert.ok(!fs.existsSync(agent(this.rename, name)), `${name} still exists`);
});

Then(prefix + '{string} is installed with the label {string}', function (name, label) {
  const definition = fs.readFileSync(agent(this.rename, name), 'utf8');
  const match = definition.match(/<key>Label<\/key>\s*<string>([^<]*)<\/string>/);
  assert.strictEqual(match && match[1], label, definition);
});

Then(prefix + 'launchctl was not called', function () {
  const { log } = this.rename;
  assert.ok(!fs.existsSync(log), fs.existsSync(log) ? fs.readFileSync(log, 'utf8') : '');
});

Then(prefix + 'the output names {string} and {string}', function (first, second) {
  const { output } = this.rename;
  for (const name of [first, second]) {
    assert.ok(output.includes(agent(this.rename, name)), `${name} is not named in:\n${output}`);
  }
});

Then(prefix + 'the {string} LaunchAgent file is unchanged', function (name) {
  assert.strictEqual(fs.readFileSync(agent(this.rename, name), 'utf8'), oldDefinition);
});

Then(prefix + 'no {string} LaunchAgent file exists', function (name) {
  assert.ok(!fs.existsSync(agent(this.rename, name)), `${name} was written`);
});
