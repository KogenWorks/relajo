const { Given, When, Then, After, BeforeAll, AfterAll } = require('@cucumber/cucumber');
const assert = require('assert');
const fs = require('fs');
const os = require('os');
const path = require('path');
const { spawn, spawnSync } = require('child_process');

let buildDir;
let relBinary;

BeforeAll({ timeout: 600000 }, function () {
  buildDir = fs.mkdtempSync(path.join(os.tmpdir(), 'rel-boot-meter-bin-'));
  relBinary = path.join(buildDir, 'rel');
  const built = spawnSync('go', ['build', '-o', relBinary, './cmd/rel'], { encoding: 'utf8' });
  assert.strictEqual(built.status, 0, built.stderr);
});

AfterAll(function () {
  if (buildDir) fs.rmSync(buildDir, { recursive: true, force: true });
});

After(async function () {
  const machine = this.bootMeter;
  if (!machine) return;
  await stopDaemon(machine);
  fs.rmSync(machine.root, { recursive: true, force: true });
});

async function stopDaemon(machine) {
  const { daemon } = machine;
  if (!daemon || daemon.exitCode !== null || daemon.signalCode !== null) return;
  const closed = new Promise((resolve) => daemon.on('close', resolve));
  daemon.kill('SIGTERM');
  await closed;
}

const pause = (milliseconds) => new Promise((resolve) => setTimeout(resolve, milliseconds));

Given('a boot meter account that reads its usage over SSH', function () {
  const root = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), 'rel-boot-meter-')));
  const home = path.join(root, 'home');
  const bin = path.join(root, 'bin');
  fs.mkdirSync(path.join(home, '.config', 'relajo'), { recursive: true });
  fs.mkdirSync(bin);
  fs.writeFileSync(
    path.join(home, '.config', 'relajo', 'config.toml'),
    `db = "${path.join(root, 'relajo.db')}"\n\n[accounts.bootmeter]\nharness = "claude"\nmeter_command = "ssh you@studio.local cat meters.json"\n`,
  );
  this.bootMeter = { root, bin, env: { HOME: home, PATH: `${bin}:/usr/bin:/bin` }, log: '' };
});

Given('the boot meter SSH command prints a traceback and fails with network unreachable', function () {
  const script = `#!/bin/sh
cat >&2 <<'TRACE'
Traceback (most recent call last):
  File "proxy.py", line 12, in <module>
    sock.connect(address)
OSError: [Errno 51] Network is unreachable
ssh: connect to host studio.local port 22: Network is unreachable
TRACE
exit 255
`;
  fs.writeFileSync(path.join(this.bootMeter.bin, 'ssh'), script, { mode: 0o755 });
});

When('rel serve polls the boot meter', { timeout: 60000 }, async function () {
  const machine = this.bootMeter;
  machine.daemon = spawn(relBinary, ['serve', '--poll', '50ms'], {
    cwd: machine.root,
    env: machine.env,
    stdio: ['ignore', 'ignore', 'pipe'],
  });
  machine.daemon.stderr.on('data', (chunk) => (machine.log += chunk));
  const deadline = Date.now() + 30000;
  while (!/bootmeter.*\n/.test(machine.log)) {
    assert.ok(Date.now() < deadline, `rel serve never reported the boot meter: ${machine.log}`);
    await pause(50);
  }
  await pause(1000);
  await stopDaemon(machine);
});

Then('rel serve logs exactly one line about the boot meter saying the network is unreachable', function () {
  const lines = this.bootMeter.log.split('\n').filter((line) => line.includes('bootmeter'));
  assert.strictEqual(lines.length, 1, this.bootMeter.log);
  assert.match(lines[0], /warning: network is unreachable/i);
});

Then('the rel serve log has no multi-line traceback', function () {
  const { log } = this.bootMeter;
  assert.doesNotMatch(log, /Traceback|File "proxy\.py"/);
  const unprefixed = log.split('\n').filter((line) => line !== '' && !line.startsWith('rel serve: '));
  assert.deepStrictEqual(unprefixed, [], log);
});
