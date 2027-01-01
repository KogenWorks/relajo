const { Given, When, Then, After } = require('@cucumber/cucumber');
const assert = require('assert');
const fs = require('fs');
const os = require('os');
const path = require('path');
const { spawnSync } = require('child_process');

const prefix = 'sign-macos-rel-binary-safe-identity: ';
const developerIdHash = 'B'.repeat(40);
const developerIdName = 'Developer ID Application: Example Corp (ABCDE12345)';
const developmentLine = `1) ${'A'.repeat(40)} "Apple Development: dev@example.com (ZZZZZ99999)"`;
const developerIdLine = `2) ${developerIdHash} "${developerIdName}"`;
const identityLists = {
  'Apple Development and Developer ID Application': [developmentLine, developerIdLine],
  'only Apple Development': [developmentLine],
  'no certificate': [],
};

After(function () {
  if (this.signing) fs.rmSync(this.signing.root, { recursive: true, force: true, maxRetries: 10, retryDelay: 200 });
});

function signing(world) {
  if (world.signing) return world.signing;
  const root = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), 'rel-sign-')));
  const state = { root, bin: path.join(root, 'bin'), tools: path.join(root, 'tools'), log: path.join(root, 'codesign.log'), env: {} };
  fs.mkdirSync(state.bin);
  fs.mkdirSync(state.tools);
  world.signing = state;
  return state;
}

function tool(state, name, body) {
  fs.writeFileSync(path.join(state.tools, name), `#!${process.execPath}\n${body}\n`, { mode: 0o755 });
}

function stubTools(state, list) {
  const lines = identityLists[list];
  assert.ok(lines, `unknown identity list ${list}`);
  const output = [...lines.map((line) => `  ${line}`), `     ${lines.length} valid identities found`, ''].join('\n');
  tool(state, 'security', `process.stdout.write(${JSON.stringify(output)});`);
  tool(state, 'codesign', `const fs = require('fs');
const args = process.argv.slice(2);
const inode = fs.statSync(args[args.length - 1]).ino;
fs.appendFileSync(${JSON.stringify(state.log)}, JSON.stringify({ args, inode }) + '\\n');
process.exit(Number(process.env.STUB_CODESIGN_EXIT || 0));`);
  state.stubbed = true;
}

function environment(state, extra) {
  const env = { ...process.env };
  delete env.RELAJO_CODESIGN_IDENTITY;
  if (state.stubbed) env.PATH = `${state.tools}${path.delimiter}${env.PATH}`;
  return { ...env, ...state.env, ...extra };
}

function installCommands() {
  const readme = fs.readFileSync('README.md', 'utf8');
  const quickstart = readme.slice(readme.indexOf('\n## Quickstart'));
  const block = quickstart.match(/```sh\n([\s\S]*?)```/);
  assert.ok(block, 'README.md has no sh block under Quickstart');
  const commands = block[1].split('\n').map((line) => line.trim()).filter((line) => line && !/^(git clone|cd) /.test(line));
  assert.ok(commands.length > 0, 'README.md Quickstart has no install command');
  return commands.join('\n');
}

function output(result) {
  return `status ${result.status}\n${result.stdout}${result.stderr}`;
}

function signatures(state) {
  if (!fs.existsSync(state.log)) return [];
  return fs.readFileSync(state.log, 'utf8').trim().split('\n').map((line) => JSON.parse(line))
    .filter((call) => call.args.some((arg) => arg === '--sign' || arg === '-s' || arg.startsWith('--sign=')));
}

function option(args, ...names) {
  for (let i = 0; i < args.length; i++) {
    if (names.includes(args[i])) return args[i + 1];
    for (const name of names) {
      if (name.startsWith('--') && args[i].startsWith(`${name}=`)) return args[i].slice(name.length + 1);
    }
  }
  return undefined;
}

function assertSigned(state, identities, detail) {
  const calls = signatures(state);
  assert.strictEqual(calls.length, 1, `codesign signing calls: got ${calls.length}, want 1\n${detail}`);
  const { args } = calls[0];
  assert.ok(identities.includes(option(args, '--sign', '-s')), `signing identity: got ${args.join(' ')}, want one of ${identities.join(' | ')}`);
  assert.strictEqual(option(args, '--identifier', '-i'), 'dev.kogen.relajo', `identifier in: ${args.join(' ')}`);
  return calls[0];
}

Given(prefix + 'the keychain holds {string}', function (list) {
  stubTools(signing(this), list);
});

Given(prefix + 'RELAJO_CODESIGN_IDENTITY is {string}', function (identity) {
  signing(this).env.RELAJO_CODESIGN_IDENTITY = identity;
});

Given(prefix + 'codesign fails', function () {
  signing(this).env.STUB_CODESIGN_EXIT = '1';
});

Given(prefix + 'an earlier rel is installed', { timeout: 115000 }, function () {
  const state = signing(this);
  const source = path.join(state.root, 'earlier.go');
  fs.writeFileSync(source, 'package main\n\nfunc main() {}\n');
  const built = spawnSync('go', ['build', '-o', path.join(state.bin, 'rel'), source], { encoding: 'utf8', timeout: 110000 });
  assert.strictEqual(built.status, 0, output(built));
});

When(prefix + 'I install rel with the README Quickstart commands', { timeout: 115000 }, function () {
  const state = signing(this);
  const rel = path.join(state.bin, 'rel');
  const kept = path.join(state.root, 'previous-rel');
  fs.rmSync(kept, { force: true });
  fs.rmSync(state.log, { force: true });
  fs.linkSync(rel, kept);
  state.previous = { inode: fs.statSync(rel).ino, bytes: fs.readFileSync(rel), kept };
  state.install = spawnSync('sh', ['-e', '-c', installCommands()], { encoding: 'utf8', env: environment(state, { GOBIN: state.bin }), timeout: 110000 });
});

Then(prefix + 'the install replaces rel with a new working file', function () {
  const state = signing(this);
  const rel = path.join(state.bin, 'rel');
  assert.strictEqual(state.install.status, 0, output(state.install));
  assert.notStrictEqual(fs.statSync(rel).ino, state.previous.inode, 'installed rel kept the old inode');
  assert.ok(fs.readFileSync(state.previous.kept).equals(state.previous.bytes), 'the earlier rel file was overwritten in place');
  const help = spawnSync(rel, ['--help'], { encoding: 'utf8' });
  assert.strictEqual(help.status, 0, output(help));
});

Then(prefix + 'the file moved into place was signed as dev.kogen.relajo with the Developer ID Application certificate', function () {
  const state = signing(this);
  const call = assertSigned(state, [developerIdHash, developerIdName], output(state.install));
  assert.strictEqual(fs.statSync(path.join(state.bin, 'rel')).ino, call.inode, 'installed rel is not the signed file moved into place');
});

Then(prefix + 'the file moved into place was signed as dev.kogen.relajo with {string}', function (identity) {
  const state = signing(this);
  const call = assertSigned(state, [identity], output(state.install));
  assert.strictEqual(fs.statSync(path.join(state.bin, 'rel')).ino, call.inode, 'installed rel is not the signed file moved into place');
});

Then(prefix + 'nothing was signed', function () {
  const calls = signatures(signing(this));
  assert.strictEqual(calls.length, 0, `codesign calls: got ${JSON.stringify(calls)}, want none`);
});

Then(prefix + 'the install fails and the earlier rel stays installed', function () {
  const state = signing(this);
  const rel = path.join(state.bin, 'rel');
  assert.notStrictEqual(state.install.status, 0, `install succeeded\n${output(state.install)}`);
  assert.strictEqual(fs.statSync(rel).ino, state.previous.inode, 'installed rel was replaced');
  assert.ok(fs.readFileSync(rel).equals(state.previous.bytes), 'installed rel bytes changed');
});

Then(prefix + 'the installed rel has the code signing identifier {string}', function (identifier) {
  const state = signing(this);
  const shown = spawnSync('codesign', ['-dv', path.join(state.bin, 'rel')], { encoding: 'utf8' });
  assert.strictEqual(shown.status, 0, output(shown));
  assert.ok(shown.stderr.split('\n').includes(`Identifier=${identifier}`), `got ${shown.stderr}, want Identifier=${identifier}`);
});

When(prefix + 'I build the {string} release binary with goreleaser', { timeout: 115000 }, function (target) {
  const state = signing(this);
  const source = path.join(state.root, `source-${target}`);
  fs.rmSync(source, { recursive: true, force: true });
  fs.rmSync(state.log, { force: true });
  const skipped = new Set(['.git', '.bin', '.kogen', 'dist']);
  fs.cpSync(process.cwd(), source, { recursive: true, filter: (file) => !skipped.has(path.relative(process.cwd(), file)) });
  state.release = spawnSync(path.resolve('.bin/goreleaser'), ['build', '--snapshot', '--clean', '--single-target'], {
    cwd: source, encoding: 'utf8', env: environment(state, { GOOS: target, GOARCH: 'arm64' }), timeout: 110000,
  });
});

function assertReleased(state) {
  assert.strictEqual(state.release.status, 0, output(state.release));
}

Then(prefix + 'the release binary was signed as dev.kogen.relajo with the Developer ID Application certificate', function () {
  const state = signing(this);
  assertReleased(state);
  const call = assertSigned(state, [developerIdHash, developerIdName], output(state.release));
  assert.strictEqual(path.basename(call.args[call.args.length - 1]), 'rel', call.args.join(' '));
});

Then(prefix + 'the release build succeeds without signing', function () {
  const state = signing(this);
  assertReleased(state);
  const calls = signatures(state);
  assert.strictEqual(calls.length, 0, `codesign calls: got ${JSON.stringify(calls)}, want none`);
});
