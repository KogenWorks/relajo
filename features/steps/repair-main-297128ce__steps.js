const assert = require('node:assert/strict');
const { spawnSync } = require('node:child_process');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const { Given, When, Then, After } = require('@cucumber/cucumber');

const PACKAGE = './runner';
const STORE_FILE = '/runner/store.go';

function go(args) {
  const res = spawnSync('go', args, { encoding: 'utf8', maxBuffer: 64 * 1024 * 1024, timeout: 100000 });
  const output = `${res.stdout || ''}${res.stderr || ''}`;
  assert.equal(res.status, 0, `go ${args.join(' ')}: got exit ${res.status}, want 0:\n${output.slice(-4000)}`);
  return output;
}

function schemaBuilds(profile) {
  const declaration = go(['tool', 'cover', `-func=${profile}`])
    .split('\n')
    .map((line) => line.trim().split(/\s+/))
    .find((fields) => fields[0].includes(`${STORE_FILE}:`) && fields[1] === 'applySchema');
  assert.ok(declaration, `coverage report: got no applySchema in ${STORE_FILE}, want it`);
  const firstLine = Number(declaration[0].split(':')[1]);
  const blocks = fs.readFileSync(profile, 'utf8')
    .split('\n')
    .filter((line) => line.includes(`${STORE_FILE}:`))
    .map((line) => ({
      start: parseInt(line.split(':')[1], 10),
      count: Number(line.split(' ').at(-1)),
    }))
    .filter((block) => block.start >= firstLine)
    .sort((a, b) => a.start - b.start);
  assert.ok(blocks.length > 0, `coverage profile: got no block for applySchema, want one`);
  return blocks[0].count;
}

Given('repair-main-297128ce: the runner package is present', function () {
  assert.ok(fs.existsSync(path.join('runner', 'store.go')), 'runner/store.go: got missing, want present');
});

When('repair-main-297128ce: these tests run in one test process', { timeout: 115000 }, function (table) {
  this.names = table.raw().map((row) => row[0]);
  this.scratch = fs.mkdtempSync(path.join(os.tmpdir(), 'repair-297128ce-'));
  this.profile = path.join(this.scratch, 'cover.out');
  this.output = go([
    'test', '-count=1', '-v', '-covermode=count', `-coverprofile=${this.profile}`,
    '-run', `^(${this.names.join('|')})$`, PACKAGE,
  ]);
});

Then('repair-main-297128ce: each of those tests passes', function () {
  const lines = this.output.split('\n');
  for (const name of this.names) {
    assert.ok(
      lines.some((line) => line.startsWith(`--- PASS: ${name} (`)),
      `go test ${PACKAGE}: got no pass for ${name} (absent, skipped or not run), want --- PASS: ${name}`,
    );
  }
});

Then('repair-main-297128ce: the database schema is built at most once', { timeout: 60000 }, function () {
  const builds = schemaBuilds(this.profile);
  assert.ok(builds <= 1, `schema builds for ${this.names.join(', ')}: got ${builds}, want at most 1`);
});

Then('repair-main-297128ce: the runner package still lists at least {int} top-level tests', { timeout: 110000 }, function (want) {
  const got = go(['test', '-list', '^Test', PACKAGE])
    .split('\n')
    .filter((line) => line.startsWith('Test')).length;
  assert.ok(got >= want, `go test -list ${PACKAGE}: got ${got} top-level tests, want at least ${want}`);
});

After(function () {
  if (this.scratch) {
    fs.rmSync(this.scratch, { recursive: true, force: true });
  }
});
