const { Given, When, Then, Before, After } = require('@cucumber/cucumber');
const assert = require('assert');
const fs = require('fs');
const os = require('os');
const path = require('path');
const { spawnSync } = require('child_process');

const tags = '@preserve-model-on-session-resume';

function fakeResumeHarness(harness, logFile) {
  const fs = require('fs');
  const args = process.argv.slice(2);
  const valued = ['--model', '--effort', '--resume', '--conversation', '--session-id', '--output-format', '--tools', '--system-prompt', '--disallowedTools', '--permission-mode', '--mode', '-c'];
  if (harness === 'agy') valued.push('--print');
  const bare = ['--print', '--verbose', '--strict-mcp-config', '--disable-slash-commands', '--json', '--skip-git-repo-check', '--approve-for-me'];
  const flags = {};
  const positional = [];
  for (let i = 0; i < args.length; i++) {
    if (valued.includes(args[i])) {
      const name = args[i];
      const value = args[++i];
      if (name === '-c') flags[value.split('=')[0]] = value.split('=')[1];
      else flags[name] = value;
    } else if (bare.includes(args[i])) flags[args[i]] = true;
    else if (args[i].startsWith('-')) {
      process.stderr.write('unknown option ' + args[i] + '\n');
      process.exit(1);
    } else positional.push(args[i]);
  }
  const call = { harness, model: flags['--model'], effort: flags['--effort'] };
  if (harness === 'claude') {
    call.headless = flags['--print'] === true;
    call.resumed = flags['--resume'];
    call.prompt = positional[0];
  } else if (harness === 'codex') {
    call.headless = positional[0] === 'exec';
    if (call.headless) positional.shift();
    call.resumed = positional[0] === 'resume' ? positional[1] : undefined;
    call.prompt = positional[0] === 'resume' ? positional[2] : positional[0];
    call.effort = flags.model_reasoning_effort;
  } else {
    call.headless = flags['--print'] !== undefined;
    call.resumed = flags['--conversation'];
    call.prompt = flags['--print'];
  }
  if (call.resumed && call.headless && (!call.model || !call.effort)) {
    process.stderr.write('model-selection rules: a headless run must name a model and an effort\n');
    process.exit(1);
  }
  fs.appendFileSync(logFile, JSON.stringify(call) + '\n');
  if (!call.resumed && harness === 'codex') process.stdout.write(JSON.stringify({ type: 'thread.started', thread_id: 'recorded-codex' }) + '\n');
  if (!call.resumed && harness === 'agy') process.stdout.write(JSON.stringify({ conversation_id: 'recorded-agy' }) + '\n');
}

Before({ tags, timeout: 600000 }, function () {
  const root = fs.mkdtempSync(path.join(os.tmpdir(), 'rel-resume-model-'));
  const world = {
    root,
    home: path.join(root, 'home'),
    bin: path.join(root, 'bin'),
    work: path.join(root, 'work'),
    db: path.join(root, 'relajo.db'),
    log: path.join(root, 'calls.jsonl'),
    rel: path.join(root, 'rel'),
  };
  this.resumeModel = world;
  for (const dir of [world.home, world.bin, world.work]) fs.mkdirSync(dir);
  const built = spawnSync('go', ['build', '-o', world.rel, './cmd/rel'], { encoding: 'utf8' });
  assert.strictEqual(built.status, 0, built.stderr);
  for (const harness of ['claude', 'codex', 'agy']) {
    const script = `#!${process.execPath}\n(${fakeResumeHarness.toString()})(${JSON.stringify(harness)}, ${JSON.stringify(world.log)});\n`;
    fs.writeFileSync(path.join(world.bin, harness), script, { mode: 0o755 });
  }
});

After({ tags }, function () {
  fs.rmSync(this.resumeModel.root, { recursive: true, force: true, maxRetries: 10, retryDelay: 100 });
});

function rel(world, ...args) {
  const env = Object.fromEntries(Object.entries(process.env).filter(([key]) => !key.startsWith('RELAJO_')));
  env.HOME = world.home;
  env.PATH = world.bin + path.delimiter + env.PATH;
  return spawnSync(world.rel, ['--db', world.db, ...args], { cwd: world.work, env, encoding: 'utf8', input: '', timeout: 60000 });
}

function startRecordedSession(world, harness, modelFlags) {
  const started = rel(world, 'sessions', 'start', harness, ...modelFlags, '--', 'first task');
  assert.strictEqual(started.status, 0, started.stdout + started.stderr);
  const listed = rel(world, 'sessions', 'list');
  assert.strictEqual(listed.status, 0, listed.stdout + listed.stderr);
  const recorded = listed.stdout.match(/recorded-(codex|agy)|[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}/);
  assert.ok(recorded, listed.stdout);
  world.sessionId = recorded[0];
  fs.rmSync(world.log);
}

function resumeCall(world, harness) {
  const calls = fs.readFileSync(world.log, 'utf8').trim().split('\n').map((line) => JSON.parse(line));
  assert.strictEqual(calls.length, 1, JSON.stringify(calls));
  assert.strictEqual(calls[0].harness, harness);
  assert.strictEqual(calls[0].resumed, world.sessionId, JSON.stringify(calls[0]));
  return calls[0];
}

Given(/^a (claude|codex|agy) session recorded with model "([^"]*)"$/, function (harness, model) {
  startRecordedSession(this.resumeModel, harness, ['--model', model]);
});

Given(/^a (claude|codex|agy) session recorded with no model$/, function (harness) {
  startRecordedSession(this.resumeModel, harness, []);
});

When('I resume the recorded session with flags {string}', function (flags) {
  const extra = flags.split(' ').filter(Boolean);
  this.resumeModel.result = rel(this.resumeModel, 'sessions', 'resume', this.resumeModel.sessionId, ...extra);
});

Then('the resume succeeds', function () {
  const { status, stdout, stderr } = this.resumeModel.result;
  assert.strictEqual(status, 0, stdout + stderr);
});

Then(/^(claude|codex|agy) resumed the recorded session with model "([^"]*)"$/, function (harness, model) {
  assert.strictEqual(resumeCall(this.resumeModel, harness).model, model);
});

Then(/^(claude|codex|agy) was given effort "([^"]*)"$/, function (harness, effort) {
  assert.strictEqual(resumeCall(this.resumeModel, harness).effort, effort);
});

Then(/^(claude|codex|agy) received the headless prompt "([^"]*)" with a model and effort$/, function (harness, prompt) {
  const call = resumeCall(this.resumeModel, harness);
  assert.strictEqual(call.headless, true);
  assert.strictEqual(call.prompt, prompt);
  assert.ok(call.model, JSON.stringify(call));
  assert.ok(call.effort, JSON.stringify(call));
});
