const { Given, When, Then, After } = require('@cucumber/cucumber');
const assert = require('node:assert/strict');
const { spawnSync } = require('node:child_process');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');

After(function () {
  if (this.agyResultResponse) {
    fs.rmSync(this.agyResultResponse.root, { recursive: true, force: true });
  }
});

function runRel(world, args) {
  const result = spawnSync(world.rel, ['--db', world.db, ...args], {
    cwd: world.root,
    env: world.env,
    encoding: 'utf8',
    timeout: 30000,
  });
  assert.strictEqual(result.status, 0, `rel ${args.join(' ')}: ${result.error ?? ''}${result.stdout}${result.stderr}`);
  return result.stdout;
}

Given('an agy worker whose stream-json lists {int} tools and ends with the result response {string}', { timeout: 600000 }, function (toolCount, response) {
  const root = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), 'rel-agy-response-')));
  const home = path.join(root, 'home');
  const binDir = path.join(root, 'bin');
  const db = path.join(root, 'relajo.db');
  const rel = path.join(root, 'rel');
  const world = {
    root,
    db,
    rel,
    env: { HOME: home, PATH: `${binDir}:/usr/bin:/bin`, RELAJO_DB: db },
    agy: path.join(binDir, 'agy'),
    waitOutput: '',
  };
  this.agyResultResponse = world;
  fs.mkdirSync(home);
  fs.mkdirSync(binDir);

  const built = spawnSync('go', ['build', '-o', rel, './cmd/rel'], { encoding: 'utf8' });
  assert.strictEqual(built.status, 0, built.stderr);

  const tools = Array.from({ length: toolCount }, (_, index) => `tool_number_${index}`);
  const answer = response.replaceAll('\\n', '\n');
  const stream = [{ event: 'init', tools }, { event: 'result', result: { response: answer } }]
    .map((event) => `${JSON.stringify(event)}\n`)
    .join('');
  fs.writeFileSync(world.agy, `#!/bin/sh\ncat <<'EOF'\n${stream}EOF\n`, { mode: 0o755 });

  runRel(world, ['capability', 'add', 'agy', '--max', '2']);
});

When('the agy job runs and I wait for it with rel job wait', function () {
  const world = this.agyResultResponse;
  const jobId = runRel(world, ['job', 'add', '--capability', 'agy', '--cwd', world.root, '--', world.agy]).trim().split('\n')[0].trim();
  assert.ok(jobId.length > 0, 'got empty job id, want a job id');
  runRel(world, ['job', 'run', jobId]);
  world.waitOutput = runRel(world, ['job', 'wait', jobId, '--timeout', '15s']);
});

Then('rel job wait displays {string} without the init tools preamble', function (answer) {
  const { waitOutput } = this.agyResultResponse;
  assert.match(waitOutput, new RegExp(`\\nresult:\\n${answer}\\n`), `got:\n${waitOutput}\nwant result ${answer}`);
  assert.ok(!waitOutput.includes('"event":"init"'), `got:\n${waitOutput}\nwant no init preamble`);
});
