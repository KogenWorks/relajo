const { Given, When, Then, BeforeAll, AfterAll, After } = require('@cucumber/cucumber');
const assert = require('assert');
const fs = require('fs');
const os = require('os');
const path = require('path');
const { spawnSync } = require('child_process');

const removedCommands = ['session', 'promise', 'inbox', 'handoff'];
let buildDir;
let relBinary;

BeforeAll({ timeout: 600000 }, function () {
  buildDir = fs.mkdtempSync(path.join(os.tmpdir(), 'rel-consolidate-bin-'));
  relBinary = path.join(buildDir, 'rel');
  const built = spawnSync('go', ['build', '-o', relBinary, './cmd/rel'], { encoding: 'utf8' });
  assert.strictEqual(built.status, 0, built.stderr);
});

AfterAll(function () {
  fs.rmSync(buildDir, { recursive: true, force: true });
});

After(function () {
  if (this.consolidated) {
    fs.rmSync(this.consolidated.root, { recursive: true, force: true, maxRetries: 10, retryDelay: 100 });
  }
});

function run(world, command, args, input = '') {
  return spawnSync(command, args, { cwd: world.work, env: world.env, encoding: 'utf8', input, timeout: 60000 });
}

function rel(world, ...args) {
  return run(world, relBinary, args);
}

function ok(world, ...args) {
  const result = rel(world, ...args);
  assert.strictEqual(result.status, 0, `rel ${args.join(' ')}: ${result.stdout}${result.stderr}`);
  return result;
}

function contains(text, ...wanted) {
  for (const want of wanted) assert.ok(text.includes(want), `got ${text}, want ${want}`);
}

Given('a fresh machine with the consolidated rel binary', function () {
  const root = fs.mkdtempSync(path.join(os.tmpdir(), 'rel-consolidate-'));
  const world = { root, home: path.join(root, 'home'), work: path.join(root, 'work'), bin: path.join(root, 'bin') };
  for (const directory of [world.home, world.work, world.bin]) fs.mkdirSync(directory);
  const claude = '#!/bin/sh\necho \'{"type":"result","subtype":"success","result":"done"}\'\n';
  fs.writeFileSync(path.join(world.bin, 'claude'), claude, { mode: 0o755 });
  fs.mkdirSync(path.join(world.home, '.config/relajo'), { recursive: true });
  fs.writeFileSync(path.join(world.home, '.config/relajo/config.toml'), '[tiers.cheap]\nharness = "claude"\nmodel = "cheap-model"\n');
  world.env = { PATH: `${world.bin}:/usr/bin:/bin:/usr/sbin:/sbin`, HOME: world.home };
  this.consolidated = world;
});

When('the top-level help is requested', function () {
  const help = ok(this.consolidated, '--help').stdout;
  const section = help.split('Available Commands:')[1].split('\n\n')[0];
  this.consolidated.listed = section.split('\n').map((line) => line.trim().split(/\s+/)[0]).filter(Boolean);
});

Then('the help lists the commands {string}', function (names) {
  for (const name of names.split(', ')) {
    assert.strictEqual(this.consolidated.listed.filter((listed) => listed === name).length, 1, `got ${this.consolidated.listed}, want ${name}`);
  }
});

Then('the help does not list the commands {string}', function (names) {
  for (const name of names.split(', ')) {
    assert.ok(!this.consolidated.listed.includes(name), `got ${this.consolidated.listed}, want no ${name}`);
  }
});

Then('each of the removed commands {string} is refused as unknown', function (names) {
  for (const name of names.split(', ')) {
    const result = rel(this.consolidated, name);
    assert.notStrictEqual(result.status, 0, `rel ${name} succeeded: ${result.stdout}`);
    contains(result.stdout + result.stderr, `unknown command "${name}"`);
  }
});

function writeTranscript(directory, id) {
  const transcript = path.join(directory, `${id}.jsonl`);
  const entry = { type: 'user', timestamp: new Date().toISOString(), message: { content: `please fix zebra in ${id}` } };
  fs.writeFileSync(transcript, `${JSON.stringify(entry)}\n`);
  return transcript;
}

function addSession(world, id) {
  const transcript = writeTranscript(world.work, id);
  ok(world, 'sessions', 'add', transcript, '--harness', 'claude', '--id', id);
}

Then('sessions are started, resumed, stopped, listed, found and shown under {string}', function (parent) {
  const world = this.consolidated;
  const projects = path.join(world.home, '.claude/projects/demo');
  fs.mkdirSync(projects, { recursive: true });
  writeTranscript(projects, 'sess-one');
  ok(world, parent, 'scan', '--home', world.home);
  contains(ok(world, parent, 'list').stdout, 'sess-one', 'state=', 'runtime_state=', 'cache_state=');
  contains(ok(world, parent, 'list', '--harness', 'claude').stdout, 'sess-one');
  ok(world, parent, 'summarize', 'sess-one');
  contains(ok(world, parent, 'find', 'zebra').stdout, 'sess-one');
  contains(ok(world, parent, 'show', 'sess-one').stdout, 'sess-one');
  contains(ok(world, parent, 'resume', 'sess-one', '--print').stdout, '--resume sess-one');
  contains(ok(world, parent, 'start', 'claude', '--model', 'm1', '--print', '--', 'hello').stdout, 'claude', 'm1');
  ok(world, parent, 'start', 'claude', '--model', 'm1', '--', 'real start');
  contains(ok(world, parent, 'stop', 'sess-one').stdout, 'stopped');
});

Then('messages are sent, read and handed off under {string}', function (parent) {
  const world = this.consolidated;
  for (const id of ['sess-from', 'sess-to', 'sess-notify']) addSession(world, id);
  const sent = ok(world, parent, 'send', 'sess-to', '--then-notify', 'sess-notify', 'status ready');
  contains(ok(world, parent, 'list', '--session', 'sess-to').stdout, 'status ready');
  contains(ok(world, parent, 'inbox').stdout, 'status ready');
  const handoff = sent.stderr.match(/handoff=(\S+)/)[1];
  contains(ok(world, parent, 'handoff', 'list').stdout, handoff, 'status=open');
  contains(ok(world, parent, 'handoff', 'done', handoff, '--proof', 'sha256:abc').stdout, 'status=done');
  ok(world, parent, 'send', 'sess-to', '--needs-owner', 'approve the push');
  contains(ok(world, parent, 'inbox', '--owner').stdout, 'approve the push');
});

Then('commitments are recorded and listed under {string}', function (parent) {
  const world = this.consolidated;
  ok(world, 'capability', 'add', 'build', '--max', '1');
  const job = ok(world, 'job', 'add', '--capability', 'build', '--', 'echo', 'ok').stdout.trim();
  const recorded = ok(world, parent, 'add', job, 'keep the flags unchanged').stdout.trim();
  contains(ok(world, parent, 'done', recorded).stdout, 'done');
  addSession(world, 'sess-commit');
  ok(world, parent, 'extract', 'sess-commit', '--force');
  ok(world, parent, 'list', '--session', 'sess-commit');
  ok(world, parent, 'remind', 'sess-commit');
});

function assertCanonical(words) {
  assert.ok(!removedCommands.includes(words[0]), `got rel ${words.join(' ')}, want a canonical command`);
}

Then('every rel example in the README is canonical and succeeds', async function () {
  const world = this.consolidated;
  const readme = fs.readFileSync('README.md', 'utf8');
  const blocks = [...readme.matchAll(/```sh\n([\s\S]*?)```/g)].map((match) => match[1]);
  const examples = blocks.flatMap((block) => block.split('\n')).map((line) => line.trim()).filter((line) => line.startsWith('rel '));
  assert.ok(examples.length >= 4, `got ${examples}, want the README rel examples`);
  for (const example of examples) {
    const words = (example.match(/"[^"]*"|\S+/g) || []).slice(1).map((word) => word.replace(/^"|"$/g, '').replace('/path/to/project', world.work));
    assertCanonical(words);
    const result = ok(world, ...words);
    if (words.includes('--background')) await jobFinishes(world, result.stdout.split('\n')[0].trim());
  }
});

async function jobFinishes(world, job) {
  let listed = '';
  for (let attempt = 0; attempt < 500; attempt++) {
    listed = ok(world, 'job', 'list').stdout;
    const line = listed.split('\n').find((candidate) => candidate.startsWith(`${job}:`)) || '';
    assert.ok(!line.includes('status=failed'), line);
    if (line.includes('status=finished')) return;
    await new Promise((resolve) => setTimeout(resolve, 100));
  }
  assert.fail(`job ${job} did not finish: ${listed}`);
}

function hookCommands(value) {
  if (Array.isArray(value)) return value.flatMap(hookCommands);
  if (value === null || typeof value !== 'object') return [];
  return Object.entries(value).flatMap(([key, child]) => (key === 'command' && typeof child === 'string' ? [child] : hookCommands(child)));
}

Then('every generated hook command is canonical and succeeds', function () {
  const world = this.consolidated;
  ok(world, 'hook', 'install', 'claude', '--global');
  ok(world, 'hook', 'install', 'agy', '--global');
  const commands = ['.claude/settings.json', '.gemini/config/hooks.json']
    .flatMap((file) => hookCommands(JSON.parse(fs.readFileSync(path.join(world.home, file), 'utf8'))));
  assert.ok(commands.length >= 6, `got ${commands}, want generated hook commands`);
  for (const command of commands) {
    assert.ok(/ hook run [a-z-]+$/.test(command), `got ${command}, want a rel hook command`);
    const result = run(world, '/bin/sh', ['-c', command], JSON.stringify({ session_id: 'sess-hook', cwd: world.work }));
    assert.strictEqual(result.status, 0, `${command}: ${result.stdout}${result.stderr}`);
  }
});
