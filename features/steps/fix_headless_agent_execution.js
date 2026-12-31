const { Given, When, Then, Before, After, BeforeAll, AfterAll, setDefaultTimeout } = require('@cucumber/cucumber');
const assert = require('assert');
const crypto = require('crypto');
const fs = require('fs');
const os = require('os');
const path = require('path');
const { spawnSync } = require('child_process');

setDefaultTimeout(120000);

let buildDir;
let relBinary;

BeforeAll({ timeout: 600000 }, function () {
  buildDir = fs.mkdtempSync(path.join(os.tmpdir(), 'rel-headless-bin-'));
  relBinary = path.join(buildDir, 'rel');
  const built = spawnSync('go', ['build', '-o', relBinary, './cmd/rel'], { encoding: 'utf8' });
  assert.strictEqual(built.status, 0, built.stderr);
});

AfterAll(function () {
  fs.rmSync(buildDir, { recursive: true, force: true });
});

function fakeHarness(harness, logFile) {
  const fs = require('fs');
  const path = require('path');
  const args = process.argv.slice(2);
  const call = { harness, args, positional: [] };
  const die = (message) => {
    process.stderr.write(message + '\n');
    process.exit(1);
  };
  const insideGitRepository = () => {
    for (let dir = process.cwd(); ; dir = path.dirname(dir)) {
      if (fs.existsSync(path.join(dir, '.git'))) return true;
      if (dir === path.dirname(dir)) return false;
    }
  };
  if (harness === 'claude') {
    const valued = ['--output-format', '--tools', '--system-prompt', '--disallowedTools', '--permission-mode', '--effort', '--model', '--session-id', '--resume'];
    const bare = ['--print', '--verbose', '--strict-mcp-config', '--disable-slash-commands'];
    for (let i = 0; i < args.length; i++) {
      if (valued.includes(args[i])) call[args[i]] = args[++i];
      else if (bare.includes(args[i])) call[args[i]] = true;
      else if (args[i].startsWith('-')) die('unknown option ' + args[i]);
      else call.positional.push(args[i]);
    }
    if (!call['--print']) die('waiting at the workspace trust prompt');
    call.prompt = call.positional[0];
    call.resumed = call['--resume'];
    call.model = call['--model'];
    call.effort = call['--effort'];
  } else if (harness === 'codex') {
    if (args[0] !== 'exec') die('waiting at the workspace trust prompt');
    const resume = args[1] === 'resume';
    const valued = ['-c', '--model'];
    const bare = ['--json', '--skip-git-repo-check'];
    if (!resume) bare.push('--approve-for-me');
    for (let i = resume ? 2 : 1; i < args.length; i++) {
      if (args[i] === '-c') {
        const [key, value] = args[++i].split('=');
        call[key] = value;
      } else if (valued.includes(args[i])) call[args[i]] = args[++i];
      else if (bare.includes(args[i])) call[args[i]] = true;
      else if (args[i].startsWith('-')) die('unexpected argument ' + args[i]);
      else call.positional.push(args[i]);
    }
    if (!call['--skip-git-repo-check'] && !insideGitRepository()) die('Not inside a trusted directory');
    call.resumed = resume ? call.positional[0] : undefined;
    call.prompt = call.positional[resume ? 1 : 0];
    call.model = call['--model'];
    call.effort = call.model_reasoning_effort;
  } else {
    const valued = ['--print', '--output-format', '--mode', '--effort', '--model', '--conversation'];
    for (let i = 0; i < args.length; i++) {
      if (valued.includes(args[i])) call[args[i]] = args[++i];
      else if (args[i] === '--dangerously-skip-permissions') call[args[i]] = true;
      else die('unexpected argument ' + args[i]);
    }
    if (call['--print'] === undefined) die('waiting at the workspace trust prompt');
    call.prompt = call['--print'];
    call.resumed = call['--conversation'];
    call.model = call['--model'];
    call.effort = call['--effort'];
  }
  fs.appendFileSync(logFile, JSON.stringify(call) + '\n');
}

Before(function () {
  const root = fs.mkdtempSync(path.join(os.tmpdir(), 'rel-headless-'));
  const world = {
    root,
    home: path.join(root, 'home'),
    bin: path.join(root, 'bin'),
    work: path.join(root, 'work'),
    db: path.join(root, 'relajo.db'),
    log: path.join(root, 'calls.jsonl'),
  };
  for (const dir of [world.home, world.bin, world.work]) fs.mkdirSync(dir);
  for (const harness of ['claude', 'codex', 'agy']) {
    const script = `#!${process.execPath}\n(${fakeHarness.toString()})(${JSON.stringify(harness)}, ${JSON.stringify(world.log)});\n`;
    fs.writeFileSync(path.join(world.bin, harness), script, { mode: 0o755 });
  }
  this.headless = world;
});

After(function () {
  fs.rmSync(this.headless.root, { recursive: true, force: true, maxRetries: 10, retryDelay: 100 });
});

function rel(world, ...args) {
  const env = Object.fromEntries(Object.entries(process.env).filter(([key]) => !key.startsWith('RELAJO_')));
  env.HOME = world.home;
  env.PATH = world.bin + path.delimiter + env.PATH;
  return spawnSync(relBinary, ['--db', world.db, ...args], { cwd: world.work, env, encoding: 'utf8', input: '', timeout: 60000 });
}

function relOk(world, ...args) {
  const result = rel(world, ...args);
  assert.strictEqual(result.status, 0, `rel ${args.join(' ')}: ${result.stdout}${result.stderr}`);
  return result.stdout.trim();
}

function calls(world) {
  if (!fs.existsSync(world.log)) return [];
  return fs.readFileSync(world.log, 'utf8').trim().split('\n').map((line) => JSON.parse(line));
}

function onlyCall(world, harness) {
  const all = calls(world);
  assert.strictEqual(all.length, 1, JSON.stringify(all));
  assert.strictEqual(all[0].harness, harness);
  return all[0];
}

function writeTranscript(file, when) {
  const timestamp = when.toISOString();
  const lines = [
    { type: 'user', timestamp, message: { content: 'fix the bug' } },
    { type: 'user', timestamp, message: { content: 'run the tests' } },
    { type: 'assistant', timestamp, message: { content: [{ type: 'text', text: 'failed' }] } },
  ];
  fs.mkdirSync(path.dirname(file), { recursive: true });
  fs.writeFileSync(file, lines.map((line) => JSON.stringify(line)).join('\n') + '\n');
}

Given('a {word} working directory', function (trust) {
  if (trust === 'trusted') fs.mkdirSync(path.join(this.headless.work, '.git'));
});

Given(/^a recorded (claude|codex|agy) session$/, function (harness) {
  const world = this.headless;
  world.sessionId = crypto.randomUUID();
  const transcript = path.join(world.root, 'session.jsonl');
  writeTranscript(transcript, new Date());
  relOk(world, 'sessions', 'add', transcript, '--harness', harness, '--id', world.sessionId);
});

Given(/^a failed (claude|codex|agy) session indexed from a transcript written (just now|a day ago)$/, function (harness, age) {
  const world = this.headless;
  world.sessionId = crypto.randomUUID();
  const when = new Date(Date.now() - (age === 'a day ago' ? 24 * 3600 * 1000 : 0));
  world.indexedId = harness === 'codex' ? `rollout-2026-12-31T10-00-00-${world.sessionId}` : world.sessionId;
  const dir = {
    claude: ['.claude', 'projects', 'repo'],
    codex: ['.codex', 'sessions', '2026', '12', '31'],
    agy: ['.agy'],
  }[harness];
  writeTranscript(path.join(world.home, ...dir, world.indexedId + '.jsonl'), when);
  relOk(world, 'sessions', 'scan', '--home', world.home);
});

Given(/^a job worked on by a (claude|codex|agy) session$/, function (worker) {
  const world = this.headless;
  relOk(world, 'capability', 'add', 'build', '--max', '1');
  world.jobId = relOk(world, 'job', 'add', '--capability', 'build', '--cwd', world.work, '--', 'echo', 'ok');
  const transcript = path.join(world.root, 'worker.jsonl');
  writeTranscript(transcript, new Date());
  relOk(world, 'sessions', 'add', transcript, '--harness', worker, '--id', 'worker-session', '--job', world.jobId);
  relOk(world, 'commitment', 'add', world.jobId, 'the handler returns 200');
  const artifact = path.join(world.work, 'change.diff');
  fs.writeFileSync(artifact, '+ return 200\n');
  relOk(world, 'job', 'artifact', world.jobId, artifact);
});

When(/^I run rel session start on (claude|codex|agy) with effort "([^"]*)" and prompt "([^"]*)"$/, function (harness, effort, prompt) {
  this.headless.result = rel(this.headless, 'sessions', 'start', harness, '--effort', effort, '--', prompt);
});

When('I resume that session with the message {string}', function (message) {
  this.headless.result = rel(this.headless, 'sessions', 'resume', this.headless.sessionId, '--message', message);
});

When('I retry that session with effort {string}', function (effort) {
  this.headless.result = rel(this.headless, 'sessions', 'retry', this.headless.indexedId, '--effort', effort);
});

When(/^I review the job with (claude|codex|agy)$/, function (reviewer) {
  this.headless.result = rel(this.headless, 'review', '--job', this.headless.jobId, '--harness', reviewer);
});

When(/^I review the job with (claude|codex|agy) using model "([^"]*)"$/, function (reviewer, model) {
  const selection = model ? ['--model', model] : [];
  this.headless.result = rel(this.headless, 'review', '--job', this.headless.jobId, '--harness', reviewer, ...selection);
});

Then('the command succeeds', function () {
  const { status, stdout, stderr } = this.headless.result;
  assert.strictEqual(status, 0, stdout + stderr);
});

Then(/^(claude|codex|agy) received the prompt "([^"]*)" with effort "([^"]*)"$/, function (harness, prompt, effort) {
  const call = onlyCall(this.headless, harness);
  assert.strictEqual(call.prompt, prompt);
  assert.strictEqual(call.effort, effort);
});

Then(/^(claude|codex|agy) resumed that session id with the prompt "([^"]*)"$/, function (harness, prompt) {
  const call = onlyCall(this.headless, harness);
  assert.strictEqual(call.resumed, this.headless.sessionId);
  assert.strictEqual(call.prompt, prompt);
});

Then(/^(claude|codex|agy) resumed that session id with an explicit model and effort "([^"]*)"$/, function (harness, effort) {
  const call = onlyCall(this.headless, harness);
  assert.strictEqual(call.resumed, this.headless.sessionId);
  assert.ok(call.model, JSON.stringify(call));
  assert.strictEqual(call.effort, effort);
});

Then(/^(claude|codex|agy) was started fresh naming the real session id, with an explicit model and effort "([^"]*)"$/, function (harness, effort) {
  const call = onlyCall(this.headless, harness);
  assert.strictEqual(call.resumed, undefined);
  assert.ok(call.prompt.includes(this.headless.sessionId), call.prompt);
  assert.ok(!call.prompt.includes('rollout-'), call.prompt);
  assert.ok(call.model, JSON.stringify(call));
  assert.strictEqual(call.effort, effort);
});

Then(/^(claude|codex|agy) reviewed with an explicit model and effort$/, function (harness) {
  const call = onlyCall(this.headless, harness);
  assert.ok(call.prompt.includes('the handler returns 200'), call.prompt);
  assert.ok(call.model, JSON.stringify(call));
  assert.strictEqual(call.effort, 'low');
});

Then('the review is refused for the model family and no harness runs', function () {
  const { status, stdout } = this.headless.result;
  assert.notStrictEqual(status, 0);
  assert.match(stdout, /review refused: .*family/);
  assert.deepStrictEqual(calls(this.headless), []);
});
