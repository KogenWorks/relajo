const { Given, When, Then, BeforeAll, AfterAll, After } = require('@cucumber/cucumber');
const assert = require('assert');
const crypto = require('crypto');
const fs = require('fs');
const os = require('os');
const path = require('path');
const { spawnSync } = require('child_process');

const alias = 'outreach';
const model = 'claude-slim-export-model';
const summary = 'rich summary line '.repeat(2000);
const firstPrompt = 'rich first prompt '.repeat(2000);
const pointers = Array.from({ length: 200 }, (_, i) => `file:pkg/module_${i}.go`);

let buildDir;
let relBinary;

BeforeAll({ timeout: 600000 }, function () {
  buildDir = fs.mkdtempSync(path.join(os.tmpdir(), 'rel-slim-export-bin-'));
  relBinary = path.join(buildDir, 'rel');
  const built = spawnSync('go', ['build', '-o', relBinary, './cmd/rel'], { encoding: 'utf8' });
  assert.strictEqual(built.status, 0, built.stderr);
});

AfterAll(function () {
  fs.rmSync(buildDir, { recursive: true, force: true });
});

After(function () {
  if (this.slimExport) fs.rmSync(this.slimExport.root, { recursive: true, force: true, maxRetries: 10, retryDelay: 200 });
});

function machine(world, name, peer) {
  const dir = path.join(world.slimExport.root, name);
  const home = path.join(dir, 'home');
  const bin = path.join(dir, 'bin');
  fs.mkdirSync(path.join(home, '.config', 'relajo'), { recursive: true });
  fs.mkdirSync(bin, { recursive: true });
  const hosts = peer ? `[hosts.${peer}]\nssh = "bot@${peer}"\n` : '';
  fs.writeFileSync(path.join(home, '.config', 'relajo', 'config.toml'), `db = "${path.join(dir, 'relajo.db')}"\n${hosts}`);
  fs.symlinkSync(relBinary, path.join(bin, 'rel'));
  const on = { name, dir, bin, env: { HOME: home, PATH: `${bin}:/usr/bin:/bin:/usr/sbin:/sbin` } };
  world.slimExport.machines[name] = on;
  return on;
}

function stubSSH(on, owner) {
  fs.writeFileSync(path.join(on.bin, 'ssh'), `#!/bin/sh
while [ $# -gt 0 ]; do
  case "$1" in bot@${owner.name}) break ;; esac
  shift
done
[ $# -gt 0 ] || exit 255
shift
case "$*" in
hostname) echo ${owner.name} ;;
*"sessions export --aliases"*) exit 255 ;;
*) cd "${owner.dir}" && HOME="${owner.env.HOME}" PATH="${owner.env.PATH}" sh -c "$*" ;;
esac
`, { mode: 0o755 });
}

function rel(on, args, input) {
  const result = spawnSync(relBinary, args, { cwd: on.dir, env: on.env, input, encoding: 'utf8', timeout: 60000, maxBuffer: 16 * 1024 * 1024 });
  assert.strictEqual(result.status, 0, `got exit ${result.status} from rel ${args.join(' ')} on ${on.name}: ${result.stdout}${result.stderr}, want 0`);
  return result.stdout;
}

function exportedRow(output, id) {
  const row = JSON.parse(output).find((candidate) => candidate.id === id);
  assert.ok(row, `got no row for ${id} in ${output.slice(0, 500)}`);
  return row;
}

function richRow(world, host) {
  const { id, cwd } = world.slimExport;
  return { id, harness: 'claude', namespace: 'default', host, cwd, model, summary, first_prompt: firstPrompt, pointers };
}

Given('a slim export host {string} with an aliased session that has a large summary, first prompt and pointers', function (name) {
  const root = fs.mkdtempSync(path.join(os.tmpdir(), 'rel-slim-export-'));
  this.slimExport = { root, machines: {}, id: crypto.randomUUID(), cwd: path.join(root, 'workspace') };
  fs.mkdirSync(this.slimExport.cwd);
  const owner = machine(this, name);
  rel(owner, ['sessions', 'import'], JSON.stringify([richRow(this, os.hostname())]));
  rel(owner, ['sessions', 'alias', 'set', alias, this.slimExport.id]);
});

function takeExport(name) {
  this.slimExport.compact = rel(this.slimExport.machines[name], ['sessions', 'export', '--aliases']);
}

Given('the alias-only export of {string} is taken', takeExport);

Then('the slim export holds the routing metadata and alias record of that session', function () {
  const { compact, id, cwd } = this.slimExport;
  const row = exportedRow(compact, id);
  assert.deepStrictEqual(
    { harness: row.harness, namespace: row.namespace, host: row.host, cwd: row.cwd, model: row.model, aliases: row.alias_records.map((record) => record.name) },
    { harness: 'claude', namespace: 'default', host: os.hostname(), cwd, model, aliases: [alias] },
  );
});

Then('the slim export holds no summary, first prompt or pointers', function () {
  const row = exportedRow(this.slimExport.compact, this.slimExport.id);
  const bulky = ['summary', 'first_prompt', 'pointers'].filter((field) => field in row);
  assert.deepStrictEqual(bulky, [], `got bulky fields ${bulky}, want none`);
});

Then('the slim export is at least 10 times smaller than the full export of {string}', function (name) {
  const full = rel(this.slimExport.machines[name], ['sessions', 'export']);
  const { compact } = this.slimExport;
  assert.ok(compact.length * 10 <= full.length, `got compact ${compact.length} bytes against full ${full.length}, want at most a tenth`);
});

Given('a machine {string} that has never seen that session', function (name) {
  stubSSH(machine(this, name, 'farbox'), this.slimExport.machines.farbox);
});

Given('a machine {string} that already has that session with its summary', function (name) {
  rel(machine(this, name), ['sessions', 'import'], JSON.stringify([richRow(this, 'farbox')]));
});

When('the compact export is imported on {string} and on {string}', function (fresh, synced) {
  const payload = this.slimExport.compact.replaceAll(`"host":"${os.hostname()}"`, '"host":"farbox"');
  rel(this.slimExport.machines[fresh], ['sessions', 'import', '--aliases'], payload);
  rel(this.slimExport.machines[synced], ['sessions', 'import', '--aliases'], payload);
  rel(this.slimExport.machines[synced], ['sessions', 'import'], payload);
});

Then('{string} resumes the alias on {string} in the session\'s folder with its model', function (name, owner) {
  const command = rel(this.slimExport.machines[name], ['sessions', 'resume', alias, '--print']);
  for (const want of [`bot@${owner}`, this.slimExport.cwd, model, this.slimExport.id]) {
    assert.ok(command.includes(want), `got ${command}, want ${want}`);
  }
});

Then('a message {string} sends to the alias reaches the session on {string}', function (name, owner) {
  const text = `hello ${crypto.randomUUID()}`;
  rel(this.slimExport.machines[name], ['message', 'send', alias, text]);
  const inbox = rel(this.slimExport.machines[owner], ['message', 'list', '--session', this.slimExport.id]);
  assert.ok(inbox.includes(text), `got ${inbox}, want ${text}`);
});

Then('{string} still has the summary, first prompt and pointers of that session', function (name) {
  const row = exportedRow(rel(this.slimExport.machines[name], ['sessions', 'export']), this.slimExport.id);
  assert.deepStrictEqual({ summary: row.summary, first_prompt: row.first_prompt, pointers: row.pointers }, { summary, first_prompt: firstPrompt, pointers });
});
