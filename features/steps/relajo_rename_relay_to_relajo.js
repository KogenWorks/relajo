const assert = require('node:assert/strict');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const { spawnSync } = require('node:child_process');
const { Given, When, Then, After } = require('@cucumber/cucumber');

const P = 'relajo-rename-relay-to-relajo: ';
const root = process.cwd();

function scratch(world) {
  world.relajoRenameTmp ??= fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), 'relajo-rename-')));
  return world.relajoRenameTmp;
}

After(function () {
  if (this.relajoRenameTmp) fs.rmSync(this.relajoRenameTmp, { recursive: true, force: true });
});

function buildRel(world) {
  if (world.relajoRenameBin) return world.relajoRenameBin;
  const bin = path.join(scratch(world), 'rel');
  const build = spawnSync('go', ['build', '-o', bin, './cmd/rel'], {
    cwd: root,
    encoding: 'utf8',
    timeout: 60000,
  });
  assert.equal(build.status, 0, `go build ./cmd/rel: got exit ${build.status}, want 0\n${build.stderr}`);
  world.relajoRenameBin = bin;
  return bin;
}

When(P + '"rel init --dry-run" runs in a fresh home directory', { timeout: 60000 }, function () {
  const bin = buildRel(this);
  const home = path.join(scratch(this), 'home');
  fs.mkdirSync(home, { recursive: true });
  const env = { ...process.env, HOME: home, PATH: '/usr/bin:/bin' };
  const result = spawnSync(bin, ['init', '--dry-run'], {
    cwd: scratch(this),
    env,
    encoding: 'utf8',
    timeout: 30000,
  });
  this.relajoRenameInit = { status: result.status, output: `${result.stdout}${result.stderr}` };
});

Then(P + 'the output uses {string} and not {string}', function (expected, forbidden) {
  const { status, output } = this.relajoRenameInit;
  assert.equal(status, 0, `rel init --dry-run: got exit ${status}, want 0\n${output}`);
  assert.ok(output.includes(expected), `rel init --dry-run output missing ${expected}:\n${output}`);
  assert.ok(!output.toLowerCase().includes(forbidden.toLowerCase()), `rel init --dry-run output still mentions ${forbidden}:\n${output}`);
});

Then(P + 'the Go module is {string}', function (expectedModule) {
  const goMod = fs.readFileSync(path.join(root, 'go.mod'), 'utf8');
  const firstLine = goMod.split('\n')[0].trim();
  assert.equal(firstLine, `module ${expectedModule}`, `go.mod: got ${firstLine}, want module ${expectedModule}`);
});

Then(P + '{string} documents the {string} transition to {string}', function (file, oldName, newName) {
  const content = fs.readFileSync(path.join(root, file), 'utf8');
  assert.ok(content.includes(oldName), `${file}: missing ${oldName}`);
  assert.ok(content.includes(newName), `${file}: missing ${newName}`);
  assert.ok(/symlink|copy/i.test(content), `${file}: missing guidance to keep ${oldName} readable during migration`);
  assert.ok(/remove/i.test(content), `${file}: missing guidance to remove ${oldName} after migration`);
});

Then(P + '{string} notes that {string} does not load {string}', function (file, tool, envFile) {
  const content = fs.readFileSync(path.join(root, file), 'utf8');
  const pattern = new RegExp(`\`${tool}\` does not load \`${envFile}\``);
  assert.ok(pattern.test(content), `${file}: missing note that ${tool} does not load ${envFile}`);
});

When(P + '{string} runs', { timeout: 115000 }, function (command) {
  const parts = command.split(' ');
  const result = spawnSync(parts[0], parts.slice(1), {
    cwd: root,
    encoding: 'utf8',
    timeout: 110000,
  });
  this.relajoRenameCmd = { status: result.status, output: `${result.stdout}${result.stderr}` };
});

Then(P + 'the command exits with code {int}', function (code) {
  const { status, output } = this.relajoRenameCmd;
  assert.equal(status, code, `got exit ${status}, want ${code}\n${output}`);
});
