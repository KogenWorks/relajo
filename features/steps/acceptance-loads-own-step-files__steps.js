const assert = require('node:assert/strict');
const crypto = require('node:crypto');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const { createRequire } = require('node:module');
const { spawnSync } = require('node:child_process');
const { Given, When, Then, After } = require('@cucumber/cucumber');

const P = 'acceptance-loads-own-step-files: ';
const root = process.cwd();
const slow = { timeout: 115000 };

After(function () {
  if (this.ownSteps) fs.rmSync(this.ownSteps.tmp, { recursive: true, force: true });
});

Given(P + 'a disposable copy of the project', function () {
  const tmp = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), 'own-steps-')));
  const dir = path.join(tmp, 'repo');
  this.ownSteps = { tmp, dir, marker: path.join(tmp, 'other-intent-hook.log'), runs: [] };
  const skipped = ['.git', '.bin', 'dist', '.kogen/local'].map((name) => path.join(root, name));
  for (const name of fs.readdirSync(root)) {
    fs.cpSync(path.join(root, name), path.join(dir, name), {
      recursive: true,
      filter: (source) => !skipped.includes(source),
    });
  }
});

Given(P + 'another Intent\'s step file with a setup hook that records that it ran', function () {
  const { dir, marker } = this.ownSteps;
  const record = `require('node:fs').appendFileSync(${JSON.stringify(marker)}, 'ran\\n')`;
  fs.writeFileSync(
    path.join(dir, 'features/steps/0-other-intent__steps.js'),
    `const { Before, BeforeAll } = require('@cucumber/cucumber');
BeforeAll(function () { ${record}; throw new Error('the setup hook of another Intent ran'); });
Before(function () { ${record}; });
`,
  );
});

Given(P + 'the copy only matches steps without running them', function () {
  fs.writeFileSync(path.join(this.ownSteps.dir, 'cucumber.json'), JSON.stringify({ default: { dryRun: true } }));
});

Given(P + 'a feature {string} of an Intent without step files', function (feature) {
  fs.mkdirSync(path.dirname(path.join(this.ownSteps.dir, feature)), { recursive: true });
  fs.writeFileSync(path.join(this.ownSteps.dir, feature), 'Feature: no step files\n  Scenario: nothing to check\n');
});

function acceptanceCommand(dir) {
  const load = createRequire(path.join(process.env.KOGEN_CUCUMBER, 'resolve.js'));
  const config = load('yaml').parse(fs.readFileSync(path.join(dir, '.kogen/project.yaml'), 'utf8'));
  return config.commands.acceptance.run;
}

function check(world, feature) {
  const { tmp, dir, runs } = world.ownSteps;
  const report = path.join(tmp, `report-${runs.length}.ndjson`);
  const env = { ...process.env, KOGEN_ACCEPTANCE_FEATURES: feature, KOGEN_ACCEPTANCE_REPORT: report };
  const result = spawnSync('sh', ['-c', acceptanceCommand(dir)], {
    cwd: dir,
    env,
    encoding: 'utf8',
    timeout: 100000,
  });
  const messages = fs.existsSync(report)
    ? fs.readFileSync(report, 'utf8').split('\n').filter(Boolean).map((line) => JSON.parse(line))
    : [];
  const run = {
    feature,
    status: result.status,
    output: `${result.stdout}${result.stderr}`,
    reported: fs.existsSync(report),
    messages,
  };
  runs.push(run);
  return run;
}

function explain(run) {
  const failures = run.messages.map((m) => m.testStepFinished?.testStepResult.message).filter(Boolean);
  return `acceptance command on ${run.feature}: exit ${run.status}\n${run.output}${failures.slice(0, 3).join('\n')}`;
}

function loadedStepFiles(run) {
  const uris = run.messages
    .map((m) => (m.stepDefinition ?? m.hook)?.sourceReference.uri)
    .filter(Boolean)
    .map((uri) => path.basename(uri));
  return [...new Set(uris)].sort();
}

When(P + 'the configured acceptance command checks {string}', slow, function (feature) {
  check(this, feature);
});

Then(P + 'the setup hook of the other Intent did not run', function () {
  const { marker, runs } = this.ownSteps;
  assert.equal(fs.existsSync(marker), false, `got the other Intent's setup hook run, want it not loaded\n${explain(runs[0])}`);
});

Then(P + 'the check passes with {int} passed scenarios', function (count) {
  const run = this.ownSteps.runs[0];
  assert.equal(run.status, 0, explain(run));
  const statuses = run.messages.map((m) => m.testStepFinished?.testStepResult.status).filter(Boolean);
  assert.deepEqual([...new Set(statuses)], ['PASSED'], explain(run));
  assert.equal(run.messages.filter((m) => m.testCaseFinished).length, count, explain(run));
});

Then(P + 'the files of the earlier Intents have the digest {string}', function (digest) {
  const walk = (name) =>
    fs.statSync(path.join(root, name)).isDirectory()
      ? fs.readdirSync(path.join(root, name)).flatMap((entry) => walk(`${name}/${entry}`))
      : [name];
  const names = fs.readdirSync(path.join(root, 'features/steps'));
  const slugs = fs
    .readFileSync(path.join(__dirname, 'acceptance-loads-own-step-files__baseline/earlier-intents.txt'), 'utf8')
    .trim()
    .split('\n');
  const hash = crypto.createHash('sha256');
  for (const slug of slugs) {
    const own = names.filter((n) => n.startsWith(slug) || n.startsWith(slug.replaceAll('-', '_')));
    const files = [...walk(`.kogen/intents/${slug}`), ...own.flatMap((n) => walk(`features/steps/${n}`))].sort((a, b) =>
      Buffer.compare(Buffer.from(a), Buffer.from(b)),
    );
    for (const file of files) {
      hash.update(`${file}\0`);
      hash.update(crypto.createHash('sha256').update(fs.readFileSync(path.join(root, file))).digest());
    }
  }
  assert.equal(hash.digest('hex'), digest, 'got changed files of earlier Intents, want them unchanged');
});

Then(P + 'the check passes having loaded only {string}', function (file) {
  const run = this.ownSteps.runs.at(-1);
  assert.deepEqual(loadedStepFiles(run), [file], explain(run));
  assert.equal(run.status, 0, explain(run));
});

Then(P + 'the check fails with a message naming {string}', function (feature) {
  const run = this.ownSteps.runs.at(-1);
  assert.notEqual(run.status, 0, `want a failure\n${explain(run)}`);
  assert.ok(run.output.includes(feature), `want the message to name ${feature}\n${explain(run)}`);
});

When(P + 'a feature outside the Intent folders uses the steps {string} and {string}', slow, function (first, second) {
  const feature = path.join(this.ownSteps.tmp, 'outside.feature');
  fs.writeFileSync(feature, `Feature: outside\n  Scenario: two Intents\n    Given ${first}\n    Given ${second}\n`);
  check(this, feature);
});

When(P + 'a feature outside the Intent folders has no scenarios', slow, function () {
  const feature = path.join(this.ownSteps.tmp, 'check.feature');
  fs.writeFileSync(feature, 'Feature: Kogen acceptance runner check\n');
  check(this, feature);
});

Then(P + 'that check passes and writes its report', function () {
  const run = this.ownSteps.runs.at(-1);
  assert.equal(run.status, 0, explain(run));
  assert.ok(run.reported, explain(run));
});
