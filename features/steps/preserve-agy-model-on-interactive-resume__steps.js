const { Given, When, Then, After } = require('@cucumber/cucumber');
const assert = require('node:assert/strict');
const { spawnSync } = require('node:child_process');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');

const tags = '@preserve-agy-model-on-interactive-resume';
const CONVERSATION = 'agy-pinned-model-conversation';

function fakeAgy(logFile, conversation) {
  require('node:fs').appendFileSync(logFile, JSON.stringify(process.argv.slice(2)) + '\n');
  process.stdout.write(JSON.stringify({ conversation_id: conversation }) + '\n');
}

function rel(world, ...args) {
  return spawnSync(world.rel, ['--db', world.db, ...args], {
    cwd: world.root, env: world.env, input: '', encoding: 'utf8', timeout: 60000,
  });
}

function succeed(result) {
  assert.equal(result.status, 0, `${result.error ?? ''}${result.stdout}${result.stderr}`);
}

After({ tags }, function () {
  if (this.agyResumeModel) fs.rmSync(this.agyResumeModel.root, { recursive: true, force: true, maxRetries: 10, retryDelay: 100 });
});

Given('an Antigravity session recorded with the execution model {string}', { timeout: 600000 }, function (model) {
  const root = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), 'agy-resume-model-')));
  const bin = path.join(root, 'bin');
  const world = {
    root,
    rel: path.join(root, 'rel'),
    db: path.join(root, 'relajo.db'),
    log: path.join(root, 'calls.jsonl'),
    env: { HOME: root, PATH: `${bin}${path.delimiter}/usr/bin${path.delimiter}/bin` },
  };
  this.agyResumeModel = world;
  fs.mkdirSync(bin);
  const script = `#!${process.execPath}\n(${fakeAgy.toString()})(${JSON.stringify(world.log)}, ${JSON.stringify(CONVERSATION)});\n`;
  fs.writeFileSync(path.join(bin, 'agy'), script, { mode: 0o755 });
  succeed(spawnSync('go', ['build', '-o', world.rel, './cmd/rel'], { encoding: 'utf8' }));
  succeed(rel(world, 'sessions', 'start', 'agy', '--model', model, '--', 'first task'));
  fs.rmSync(world.log);
});

When('I resume that Antigravity session with {string}', function (flags) {
  succeed(rel(this.agyResumeModel, 'sessions', 'resume', CONVERSATION, ...flags.split(' ').filter(Boolean)));
});

function resumedArguments(world) {
  const calls = fs.readFileSync(world.log, 'utf8').trim().split('\n').map((line) => JSON.parse(line));
  assert.equal(calls.length, 1, JSON.stringify(calls));
  const [args] = calls;
  assert.equal(args[args.indexOf('--conversation') + 1], CONVERSATION, JSON.stringify(args));
  return args;
}

Then('Antigravity is resumed without a model', function () {
  const args = resumedArguments(this.agyResumeModel);
  assert.ok(!args.includes('--model'), `got ${JSON.stringify(args)}, want no --model`);
});

Then('Antigravity is resumed with the model {string}', function (model) {
  const args = resumedArguments(this.agyResumeModel);
  assert.ok(args.includes('--model'), `got ${JSON.stringify(args)}, want --model ${model}`);
  assert.equal(args[args.indexOf('--model') + 1], model, JSON.stringify(args));
});
