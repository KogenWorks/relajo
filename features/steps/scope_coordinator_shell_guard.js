const { Given, When, Then, Before, After } = require('@cucumber/cucumber');
const assert = require('assert');
const fs = require('fs');
const os = require('os');
const path = require('path');
const { spawnSync } = require('child_process');

const tags = '@scope-coordinator-shell-guard';

Before({ tags, timeout: 600000 }, function () {
  const root = fs.mkdtempSync(path.join(os.tmpdir(), 'rel-coordinator-guard-'));
  const world = { root, rel: path.join(root, 'rel'), db: path.join(root, 'relajo.db') };
  this.coordinatorGuard = world;
  const built = spawnSync('go', ['build', '-o', world.rel, './cmd/rel'], { encoding: 'utf8' });
  assert.strictEqual(built.status, 0, built.stderr);
});

After({ tags }, function () {
  fs.rmSync(this.coordinatorGuard.root, { recursive: true, force: true });
});

Given(/^a (normal interactive|coordinator-mode) session with the pre-tool-use hook$/, function (session) {
  const env = Object.fromEntries(Object.entries(process.env).filter(([key]) => !key.startsWith('RELAJO_')));
  env.HOME = this.coordinatorGuard.root;
  if (session === 'coordinator-mode') env.RELAJO_ROLE = 'coordinator';
  this.coordinatorGuard.env = env;
});

When('the hook checks the shell command {string}', function (command) {
  const world = this.coordinatorGuard;
  world.result = spawnSync(world.rel, ['--db', world.db, 'hook', 'run', 'pre-tool-use'], {
    cwd: world.root,
    env: world.env,
    encoding: 'utf8',
    input: JSON.stringify({ tool_name: 'Bash', tool_input: { command } }),
    timeout: 60000,
  });
  assert.strictEqual(world.result.status, 0, world.result.stdout + world.result.stderr);
});

Then('the hook allows the shell command', function () {
  assert.strictEqual(this.coordinatorGuard.result.stdout.trim(), '');
});

Then('the hook blocks the shell command mentioning {string}', function (reason) {
  const { stdout } = this.coordinatorGuard.result;
  assert.ok(stdout.trim(), `got no hook output, want a denial mentioning ${reason}`);
  const decision = JSON.parse(stdout).hookSpecificOutput;
  assert.strictEqual(decision.permissionDecision, 'deny');
  assert.ok(decision.permissionDecisionReason.includes(reason), `got reason ${JSON.stringify(decision.permissionDecisionReason)}, want ${reason}`);
});
