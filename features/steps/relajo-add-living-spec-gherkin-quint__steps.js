const assert = require('node:assert/strict');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const { spawnSync } = require('node:child_process');
const { createRequire } = require('node:module');
const { Given, When, Then, After } = require('@cucumber/cucumber');

const P = 'relajo-add-living-spec-gherkin-quint: ';
const root = process.cwd();
const slow = { timeout: 115000 };
const tools = () => createRequire(path.join(process.env.KOGEN_CUCUMBER, 'x.js'));

function scratch(world) {
  world.relajoSpecTmp ??= fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), 'relajo-spec-')));
  return world.relajoSpecTmp;
}

After(function () {
  if (this.relajoSpecTmp) fs.rmSync(this.relajoSpecTmp, { recursive: true, force: true });
});

function check(world, env = process.env) {
  const result = spawnSync('sh', [path.join(scratch(world), 'spec', 'check.sh')], {
    cwd: scratch(world),
    env,
    encoding: 'utf8',
    timeout: 100000,
  });
  return { status: result.status, output: `${result.stdout}${result.stderr}` };
}

function assertPasses(result) {
  assert.equal(result.status, 0, `sh spec/check.sh: got exit ${result.status}, want 0\n${result.output}`);
}

function assertFails(result) {
  assert.ok(
    Number.isInteger(result.status) && result.status !== 0,
    `sh spec/check.sh: got exit ${result.status}, want a nonzero exit\n${result.output}`,
  );
}

function quintWrapper(world, failing = '') {
  const dir = scratch(world);
  const wrapper = path.join(dir, `quint-${failing || 'record'}.js`);
  const log = path.join(dir, 'quint.log');
  fs.writeFileSync(
    wrapper,
    `const fs = require('node:fs');
const { spawnSync } = require('node:child_process');
const args = process.argv.slice(2);
if (args[0] === ${JSON.stringify(failing)}) process.exit(1);
const result = spawnSync(process.execPath, [${JSON.stringify(process.env.KOGEN_QUINT)}, ...args], { encoding: 'utf8' });
process.stdout.write(result.stdout);
process.stderr.write(result.stderr);
const files = args.filter((a) => a.endsWith('.qnt')).map((a) => fs.realpathSync(a));
fs.appendFileSync(${JSON.stringify(log)}, JSON.stringify({ args, files, status: result.status, output: result.stdout + result.stderr }) + '\\n');
process.exit(result.status ?? 1);
`,
  );
  return { wrapper, log };
}

const seeded = (args) => args.some((a) => /^--seed(=|$)/.test(a));

Given(P + 'a disposable copy of the spec directory', function () {
  const source = path.join(root, 'spec');
  if (fs.existsSync(source)) fs.cpSync(source, path.join(scratch(this), 'spec'), { recursive: true });
});

When(P + 'the spec check runs with the Quint calls recorded', slow, function () {
  const { wrapper, log } = quintWrapper(this);
  this.relajoSpecResult = check(this, { ...process.env, KOGEN_QUINT: wrapper });
  this.relajoSpecCalls = fs.existsSync(log)
    ? fs.readFileSync(log, 'utf8').trim().split('\n').map((line) => JSON.parse(line))
    : [];
});

Then(P + 'the spec check exits with code {int}', function (code) {
  const { status, output } = this.relajoSpecResult;
  assert.equal(status, code, `sh spec/check.sh: got exit ${status}, want ${code}\n${output}`);
});

Then(P + 'every file in {string} parses as Gherkin with at least one scenario', function (folder) {
  const gherkin = tools()('@cucumber/gherkin');
  const messages = tools()('@cucumber/messages');
  const dir = path.join(root, folder);
  const files = fs.readdirSync(dir).filter((name) => name.endsWith('.feature'));
  assert.ok(files.length > 0, `${folder}: got no .feature files, want at least one`);
  for (const file of files) {
    const parser = new gherkin.Parser(
      new gherkin.AstBuilder(messages.IdGenerator.uuid()),
      new gherkin.GherkinClassicTokenMatcher(),
    );
    const document = parser.parse(fs.readFileSync(path.join(dir, file), 'utf8'));
    const children = document.feature?.children ?? [];
    const scenarios = children.flatMap((c) => (c.rule ? c.rule.children : [c])).filter((c) => c.scenario);
    assert.ok(scenarios.length > 0, `${folder}/${file}: got no scenario, want at least one`);
  }
});

Then(P + 'the Quint tests of a model in {string} ran with a fixed seed and at least one passed', function (folder) {
  const model = path.join(scratch(this), folder) + path.sep;
  const call = this.relajoSpecCalls.find(
    (c) => c.args[0] === 'test' && seeded(c.args) && c.status === 0 &&
      c.files.some((f) => f.startsWith(model)) && /[1-9]\d* passing/.test(c.output),
  );
  assert.ok(call, `got Quint calls ${JSON.stringify(this.relajoSpecCalls)}, want a seeded passing "quint test" of ${folder}`);
  this.relajoSpecModels = call.files;
});

Then(P + 'a Quint run of that model checked a safety invariant with a fixed seed and passed', function () {
  const call = this.relajoSpecCalls.find(
    (c) => c.args[0] === 'run' && seeded(c.args) && c.status === 0 &&
      c.args.some((a) => /^--invariants?(=|$)/.test(a)) && c.files.some((f) => this.relajoSpecModels.includes(f)),
  );
  assert.ok(call, `got Quint calls ${JSON.stringify(this.relajoSpecCalls)}, want a seeded passing "quint run" with an invariant`);
});

Then(P + '{string} mentions {string}', function (file, text) {
  assert.ok(fs.readFileSync(path.join(root, file), 'utf8').includes(text), `${file}: want it to mention ${text}`);
});

Then(P + 'the spec check passes before and fails after an unparsable feature file is added', slow, function () {
  assertPasses(check(this));
  fs.writeFileSync(
    path.join(scratch(this), 'spec', 'features', 'zz_unparsable.feature'),
    'Feature: Unparsable\n\n  Scenario: Unparsable\n    Given a step\n    this line is not Gherkin\n',
  );
  assertFails(check(this));
});

Then(P + 'the spec check passes before and fails after Quint {string} is made to fail', slow, function (command) {
  assertPasses(check(this));
  const { wrapper } = quintWrapper(this, command);
  assertFails(check(this, { ...process.env, KOGEN_QUINT: wrapper }));
});

function installedKogen(world, place) {
  const dir = scratch(world);
  const install = path.join(dir, 'kogen-root');
  const home = path.join(dir, 'home');
  const bin = path.join(dir, 'path');
  const quintModules = path.resolve(process.env.KOGEN_QUINT, '../../../../..');
  for (const d of [`${install}/bin`, `${install}/lib/cucumber`, `${install}/lib/quint`, `${home}/.local/lib`, bin]) {
    fs.mkdirSync(d, { recursive: true });
  }
  fs.writeFileSync(`${install}/node-path`, `${process.execPath}\n`);
  fs.symlinkSync(process.env.KOGEN_CUCUMBER, `${install}/lib/cucumber/node_modules`);
  fs.symlinkSync(quintModules, `${install}/lib/quint/node_modules`);
  if (place === 'on PATH') {
    fs.writeFileSync(`${install}/bin/kogen`, '#!/bin/sh\nexit 0\n', { mode: 0o755 });
    fs.symlinkSync(`${install}/bin/kogen`, `${bin}/kogen`);
  } else {
    fs.symlinkSync(install, `${home}/.local/lib/kogen`);
  }
  const env = { ...process.env, HOME: home, PATH: `${bin}:/usr/bin:/bin` };
  delete env.KOGEN_NODE;
  delete env.KOGEN_CUCUMBER;
  delete env.KOGEN_QUINT;
  return env;
}

for (const place of ['on PATH', 'under the home dir']) {
  Then(
    P + `the spec check passes without KOGEN_NODE, KOGEN_CUCUMBER and KOGEN_QUINT when Kogen is installed ${place}`,
    slow,
    function () {
      assertPasses(check(this, installedKogen(this, place)));
    },
  );
}

Then(P + 'the project checks are:', function (table) {
  const yaml = tools()('yaml');
  const project = yaml.parse(fs.readFileSync(path.join(root, '.kogen', 'project.yaml'), 'utf8'));
  const got = project.commands.checks.map(({ name, run }) => ({ name, run }));
  assert.deepEqual(got, table.hashes());
});
