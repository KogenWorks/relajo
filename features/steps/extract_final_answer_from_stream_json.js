const { Given, When, Then, After, BeforeAll, AfterAll } = require('@cucumber/cucumber');
const assert = require('node:assert/strict');
const { spawnSync } = require('node:child_process');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');

let streamBuildDir;
let streamRelBinary;

BeforeAll({ timeout: 600000 }, function () {
  streamBuildDir = fs.mkdtempSync(path.join(os.tmpdir(), 'rel-stream-json-bin-'));
  streamRelBinary = path.join(streamBuildDir, 'rel');
  const built = spawnSync('go', ['build', '-o', streamRelBinary, './cmd/rel'], { encoding: 'utf8' });
  assert.strictEqual(built.status, 0, built.stderr);
});

AfterAll(function () {
  if (streamBuildDir) fs.rmSync(streamBuildDir, { recursive: true, force: true });
});

After(function () {
  if (this.extractFinalAnswerStream) {
    fs.rmSync(this.extractFinalAnswerStream.root, { recursive: true, force: true });
  }
});

function runRelStream(world, args) {
  const result = spawnSync(streamRelBinary, ['--db', world.db, ...args], {
    cwd: world.root,
    env: world.env,
    encoding: 'utf8',
    timeout: 30000,
  });
  assert.strictEqual(result.status, 0, `rel ${args.join(' ')}: ${result.error ?? ''}${result.stdout}${result.stderr}`);
  return result.stdout;
}

Given('a relajo workspace with a fake agy worker that emits stream-json with final answer {string}', function (answer) {
  const root = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), 'rel-stream-json-')));
  const home = path.join(root, 'home');
  const binDir = path.join(root, 'bin');
  const db = path.join(root, 'relajo.db');
  fs.mkdirSync(home, { recursive: true });
  fs.mkdirSync(binDir, { recursive: true });

  const initLine = JSON.stringify({ event: 'init', tools: ['read_file', 'write_file', 'edit_file', 'run_command'] });
  const resultLine = JSON.stringify({ event: 'result', result: answer });
  const rawStream = `${initLine}\n${resultLine}\n`;

  const agyScript = path.join(binDir, 'agy');
  fs.writeFileSync(agyScript, `#!/bin/sh\ncat <<'EOF'\n${rawStream}EOF\n`, { mode: 0o755 });

  const world = {
    root,
    home,
    db,
    rawStream,
    env: { HOME: home, PATH: `${binDir}:/usr/bin:/bin`, RELAJO_DB: db },
    jobId: '',
    waitOutput: '',
  };
  this.extractFinalAnswerStream = world;

  runRelStream(world, ['capability', 'add', 'agy', '--max', '2']);
  world.agyScript = agyScript;
});

When('I run a headless job and wait for it with rel job wait', function () {
  const world = this.extractFinalAnswerStream;
  const submitOut = runRelStream(world, ['job', 'add', '--capability', 'agy', '--cwd', world.root, '--', world.agyScript]);
  const jobId = submitOut.trim().split('\n')[0].trim();
  assert.ok(jobId.length > 0, `expected job id in submit output: ${submitOut}`);
  world.jobId = jobId;
  runRelStream(world, ['job', 'run', jobId]);
  world.waitOutput = runRelStream(world, ['job', 'wait', world.jobId, '--timeout', '15s']);
});

Then('the wait output contains {string} and omits the init preamble', function (answer) {
  const world = this.extractFinalAnswerStream;
  assert.ok(world.waitOutput.includes(answer), `expected wait output to contain ${answer}, got:\n${world.waitOutput}`);
  assert.ok(!world.waitOutput.includes('{"event":"init"'), `expected wait output to omit init preamble, got:\n${world.waitOutput}`);
});

Then('the file at result_path contains the full raw stream-json including the init event', function () {
  const world = this.extractFinalAnswerStream;
  const match = world.waitOutput.match(/result_path=([^\s]+)/);
  assert.ok(match, `expected result_path= in wait output, got:\n${world.waitOutput}`);
  const resultPath = match[1];
  const contents = fs.readFileSync(resultPath, 'utf8');
  assert.ok(contents.includes('{"event":"init"'), `expected raw file to include init event, got:\n${contents}`);
  assert.ok(contents.includes('{"event":"result"'), `expected raw file to include result event, got:\n${contents}`);
});
