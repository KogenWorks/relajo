const assert = require('node:assert/strict');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const { spawnSync } = require('node:child_process');
const { Given, When, Then, After } = require('@cucumber/cucumber');

const P = 'check-all-quint-models: ';
const root = process.cwd();
const slow = { timeout: 300000 };

function quintFiles(dir) {
  return fs.readdirSync(dir, { withFileTypes: true }).flatMap((entry) => {
    const full = path.join(dir, entry.name);
    if (entry.isDirectory()) return entry.name === '.git' ? [] : quintFiles(full);
    return entry.name.endsWith('.qnt') ? [full] : [];
  });
}

function check(world) {
  const { dir, wrapper } = world.checkAllQuint;
  const result = spawnSync('sh', [path.join(dir, 'spec', 'check.sh')], {
    cwd: dir,
    env: { ...process.env, KOGEN_QUINT: wrapper },
    encoding: 'utf8',
    timeout: 280000,
  });
  return { status: result.status, output: `${result.stdout}${result.stderr}` };
}

After(function () {
  if (this.checkAllQuint) fs.rmSync(this.checkAllQuint.dir, { recursive: true, force: true });
});

Given(P + 'a disposable copy of the spec directory and every Quint file', function () {
  const dir = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), 'check-all-quint-')));
  const wrapper = path.join(dir, 'quint-record.js');
  const log = path.join(dir, 'quint.log');
  const models = quintFiles(root).map((file) => path.relative(root, file));
  this.checkAllQuint = { dir, wrapper, log, models };
  assert.ok(models.length > 0, 'got no .qnt file in the repository, want at least one');
  fs.cpSync(path.join(root, 'spec'), path.join(dir, 'spec'), { recursive: true });
  for (const model of models) {
    fs.mkdirSync(path.dirname(path.join(dir, model)), { recursive: true });
    fs.copyFileSync(path.join(root, model), path.join(dir, model));
  }
  fs.writeFileSync(
    wrapper,
    `const fs = require('node:fs');
const { spawnSync } = require('node:child_process');
const args = process.argv.slice(2);
const result = spawnSync(process.execPath, [${JSON.stringify(process.env.KOGEN_QUINT)}, ...args], { encoding: 'utf8' });
process.stdout.write(result.stdout);
process.stderr.write(result.stderr);
const files = args.filter((a) => a.endsWith('.qnt')).map((a) => fs.realpathSync(a));
fs.appendFileSync(${JSON.stringify(log)}, JSON.stringify({ args, files, status: result.status }) + '\\n');
process.exit(result.status ?? 1);
`,
  );
});

When(P + 'the spec check runs with the Quint calls recorded', slow, function () {
  const state = this.checkAllQuint;
  state.result = check(this);
  state.calls = fs.existsSync(state.log)
    ? fs.readFileSync(state.log, 'utf8').trim().split('\n').map((line) => JSON.parse(line))
    : [];
});

function modelsWithout(world, matches) {
  const { dir, models, calls } = world.checkAllQuint;
  return models.filter((model) => !calls.some((call) => call.files.includes(path.join(dir, model)) && matches(call)));
}

const seededPass = (command) => (call) =>
  call.args[0] === command && call.status === 0 && call.args.some((a) => /^--seed(=|$)/.test(a));

Then(P + 'every Quint file was passed to Quint', function () {
  assert.deepEqual(modelsWithout(this, () => true), [], 'got Quint files the spec check never used, want none');
});

Then(P + 'every Quint file passed a seeded "quint test"', function () {
  assert.deepEqual(modelsWithout(this, seededPass('test')), [], 'got Quint files without a passing test, want none');
});

Then(P + 'every Quint file passed a seeded "quint run" with an invariant', function () {
  const passes = seededPass('run');
  const matches = (call) => passes(call) && call.args.some((a) => /^--invariants?=./.test(a));
  assert.deepEqual(modelsWithout(this, matches), [], 'got Quint files without a passing safety run, want none');
});

Then(P + 'the spec check exits with code {int}', function (code) {
  const { status, output } = this.checkAllQuint.result;
  assert.equal(status, code, `sh spec/check.sh: got exit ${status}, want ${code}\n${output}`);
});

When(P + 'a model with a violated invariant is added outside the spec directory', slow, function () {
  const folder = path.join(this.checkAllQuint.dir, 'elsewhere');
  fs.mkdirSync(folder);
  fs.writeFileSync(
    path.join(folder, 'violated.qnt'),
    `module violated {
  var count: int
  action init = count' = 0
  action step = count' = count + 1
  // invariant: countStaysZero
  val countStaysZero = count == 0
}
`,
  );
  this.checkAllQuint.result = check(this);
});

Then(P + 'the spec check fails on that invariant', function () {
  const { status, output } = this.checkAllQuint.result;
  assert.ok(Number.isInteger(status) && status !== 0, `sh spec/check.sh: got exit ${status}, want nonzero\n${output}`);
  assert.match(output, /Invariant violated/);
});
