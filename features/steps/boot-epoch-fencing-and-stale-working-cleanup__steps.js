const { Given, When, Then, After, BeforeAll, AfterAll } = require('@cucumber/cucumber');
const assert = require('assert');
const fs = require('fs');
const os = require('os');
const path = require('path');
const { spawn, spawnSync } = require('child_process');
const { DatabaseSync } = require('node:sqlite');

let buildDir;
let relBinary;

BeforeAll({ timeout: 600000 }, function () {
  buildDir = fs.mkdtempSync(path.join(os.tmpdir(), 'rel-boot-bin-'));
  relBinary = path.join(buildDir, 'rel');
  const built = spawnSync('go', ['build', '-o', relBinary, './cmd/rel'], { encoding: 'utf8' });
  assert.strictEqual(built.status, 0, built.stderr);
});

AfterAll(function () {
  fs.rmSync(buildDir, { recursive: true, force: true });
});

After({ timeout: 60000 }, async function () {
  const machine = this.bootMachine;
  if (!machine) return;
  for (const child of machine.children) await kill(child);
  for (const pid of recordedPids(machine)) {
    if (alive(pid)) process.kill(pid, 'SIGKILL');
  }
  if (machine.holder) machine.holder.close();
  fs.rmSync(machine.root, { recursive: true, force: true, maxRetries: 20, retryDelay: 100 });
});

const pause = (milliseconds) => new Promise((resolve) => setTimeout(resolve, milliseconds));

function machineOf(world) {
  if (world.bootMachine) return world.bootMachine;
  const root = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), 'rel-boot-')));
  const home = path.join(root, 'home');
  const bin = path.join(root, 'bin');
  fs.mkdirSync(path.join(home, '.config', 'relajo'), { recursive: true });
  fs.mkdirSync(bin);
  const db = path.join(root, 'relajo.db');
  fs.writeFileSync(path.join(home, '.config', 'relajo', 'config.toml'), `db = "${db}"\n[tiers.cheap]\nharness = "claude"\nmodel = "haiku"\n`);
  fs.writeFileSync(path.join(bin, 'claude'), `#!/bin/sh\necho $$ >> '${path.join(root, 'pids')}'\nexec sleep 45\n`, { mode: 0o755 });
  world.bootMachine = { root, db, env: { HOME: home, PATH: `${bin}:/usr/bin:/bin` }, children: [] };
  rel(world.bootMachine, ['capability', 'add', 'worker', '--max', '4']);
  return world.bootMachine;
}

function rel(machine, args, input = '') {
  const result = spawnSync(relBinary, args, { cwd: machine.root, env: machine.env, encoding: 'utf8', input, timeout: 60000 });
  assert.strictEqual(result.status, 0, `rel ${args.join(' ')}: ${result.error ?? ''}${result.stdout}${result.stderr}`);
  return result.stdout;
}

function start(machine, args, options = {}) {
  const child = spawn(relBinary, args, { cwd: machine.root, env: machine.env, stdio: ['ignore', 'ignore', 'pipe'], ...options });
  child.log = '';
  child.stderr.on('data', (chunk) => { child.log += chunk; });
  machine.children.push(child);
  return child;
}

async function kill(child) {
  if (child.exitCode !== null || child.signalCode !== null) return;
  const closed = new Promise((resolve) => child.on('exit', resolve));
  child.kill('SIGKILL');
  await closed;
  child.stderr.destroy();
}

function recordedPids(machine) {
  const file = path.join(machine.root, 'pids');
  return fs.existsSync(file) ? fs.readFileSync(file, 'utf8').split('\n').filter(Boolean).map(Number) : [];
}

function alive(pid) {
  const state = spawnSync('ps', ['-p', String(pid), '-o', 'stat='], { encoding: 'utf8' });
  return state.status === 0 && !state.stdout.trim().startsWith('Z');
}

async function eventually(check, describe, milliseconds = 10000) {
  const deadline = Date.now() + milliseconds;
  while (!check()) {
    assert.ok(Date.now() < deadline, `timed out: ${describe()}`);
    await pause(50);
  }
}

const jobLine = (machine) => rel(machine, ['job', 'list']).split('\n').find((line) => line.startsWith(`${machine.job}:`)) ?? '';

const sessionRow = (machine) => JSON.parse(rel(machine, ['sessions', 'list', '--json', '--full'])).find((row) => JSON.stringify(row).includes(machine.session));

const currentBootID = () => (process.platform === 'darwin'
  ? spawnSync('/usr/sbin/sysctl', ['-n', 'kern.bootsessionuuid'], { encoding: 'utf8' }).stdout
  : fs.readFileSync('/proc/sys/kernel/random/boot_id', 'utf8')).trim();

function bootTime() {
  if (process.platform === 'darwin') {
    return Number(/sec = (\d+)/.exec(spawnSync('/usr/sbin/sysctl', ['-n', 'kern.boottime'], { encoding: 'utf8' }).stdout)[1]);
  }
  return Number(/^btime (\d+)$/m.exec(fs.readFileSync('/proc/stat', 'utf8'))[1]);
}

function moveRecordsBeforeThisBoot(machine) {
  const shift = Math.floor(Date.now() / 1000) - bootTime() + 3600;
  const bootID = currentBootID();
  const db = new DatabaseSync(machine.db);
  db.exec('PRAGMA busy_timeout = 5000');
  for (const table of ['jobs', 'sessions']) {
    for (const column of db.prepare(`PRAGMA table_info(${table})`).all()) {
      db.prepare(`UPDATE ${table} SET "${column.name}" = 'an-earlier-boot' WHERE "${column.name}" = ?`).run(bootID);
      if (column.name.endsWith('_at')) {
        db.prepare(`UPDATE ${table} SET "${column.name}" = "${column.name}" - ? WHERE "${column.name}" > 1000000000 AND "${column.name}" < 10000000000 AND ? != 'lease_expires_at'`).run(shift, column.name);
      }
    }
  }
  db.close();
}

Given('a runner that was killed while a job was running whose process id still looks alive', { timeout: 60000 }, async function () {
  const machine = machineOf(this);
  const script = `echo $$ >> '${path.join(machine.root, 'pids')}'; exec sleep 45`;
  machine.job = rel(machine, ['job', 'add', '--capability', 'worker', '--cwd', machine.root, '--', '/bin/sh', '-c', script]).trim();
  const runner = start(machine, ['serve', '--poll', '50ms']);
  await eventually(() => recordedPids(machine).length === 1, () => `the job never started: ${runner.log}`);
  await pause(500);
  await kill(runner);
  assert.match(jobLine(machine), /status=running/);
});

Given('a working session known only from its hooks', function () {
  const machine = machineOf(this);
  machine.session = '11111111-2222-4333-8444-555555555555';
  const transcript = path.join(machine.root, 'transcript.jsonl');
  fs.writeFileSync(transcript, `${JSON.stringify({ type: 'user', timestamp: new Date().toISOString(), message: { content: 'work' } })}\n`);
  machine.transcript = transcript;
  const input = JSON.stringify({ session_id: machine.session, transcript_path: transcript, cwd: machine.root, tool_name: 'Bash', tool_input: { command: 'true' }, tool_response: 'ok' });
  rel(machine, ['hook', 'run', 'post-tool-use'], input);
  assert.strictEqual(sessionRow(machine).state, 'working');
  assert.strictEqual(sessionRow(machine).live_runtime_state, 'busy');
});

Given('a started session whose processes were killed without a clean exit', { timeout: 60000 }, async function () {
  const machine = machineOf(this);
  const harness = path.join(machine.root, 'bin', 'claude');
  const idFile = path.join(machine.root, 'session-id');
  fs.writeFileSync(harness, `#!/bin/sh
echo $$ >> '${path.join(machine.root, 'pids')}'
while [ $# -gt 1 ]; do [ "$1" = --session-id ] && id=$2; shift; done
printf '{"session_id":"%s"}\\n' "$id" | '${relBinary}' hook run post-tool-use
echo "$id" > '${idFile}'
exec sleep 45
`, { mode: 0o755 });
  const starter = start(machine, ['sessions', 'start', 'claude', '--', 'work']);
  await eventually(() => fs.existsSync(idFile), () => `the session never started: ${starter.log}`, 30000);
  await pause(500);
  await kill(starter);
  for (const pid of recordedPids(machine)) process.kill(pid, 'SIGKILL');
  await eventually(() => !recordedPids(machine).some(alive), () => 'the session process is still alive');
  machine.session = fs.readFileSync(idFile, 'utf8').trim();
  assert.ok(machine.session, 'the harness was given no session id');
});

Given('the host has rebooted since', function () {
  const machine = this.bootMachine;
  if (machine.transcript) {
    const before = new Date((bootTime() - 3600) * 1000).toISOString();
    fs.writeFileSync(machine.transcript, `${JSON.stringify({ type: 'user', timestamp: before, message: { content: 'work' } })}\n`);
  }
  moveRecordsBeforeThisBoot(machine);
});

Given('a database with an uncheckpointed write-ahead log', function () {
  const machine = machineOf(this);
  machine.holder = new DatabaseSync(machine.db);
  machine.holder.prepare('SELECT COUNT(*) FROM jobs').get();
  rel(machine, ['capability', 'add', 'spare', '--max', '3']);
  assert.ok(fs.statSync(`${machine.db}-wal`).size > 0, 'the log is empty before the daemon starts');
});

When('the daemon starts', async function () {
  const machine = this.bootMachine;
  machine.daemon = start(machine, ['serve', '--poll', '50ms']);
  await eventually(() => machine.daemon.log.includes('started host='), () => `the daemon never started: ${machine.daemon.log}`);
});

Then('the job is failed well within its lease', async function () {
  const machine = this.bootMachine;
  await eventually(() => /status=failed/.test(jobLine(machine)), () => `got ${jobLine(machine)}; daemon log: ${machine.daemon.log}`, 3000);
});

Then('the process holding that id is not signalled', function () {
  assert.ok(alive(recordedPids(this.bootMachine)[0]), 'the daemon killed a process by a pre-boot id');
});

Then('the session is listed as inactive', function () {
  const row = sessionRow(this.bootMachine);
  assert.notStrictEqual(row.state, 'working', JSON.stringify(row));
  assert.ok(['dead', 'ended'].includes(row.live_runtime_state), JSON.stringify(row));
});

Then('the session is still listed as working', function () {
  const row = sessionRow(this.bootMachine);
  assert.strictEqual(row.state, 'working', JSON.stringify(row));
  assert.strictEqual(row.live_runtime_state, 'busy', JSON.stringify(row));
});

Then('the write-ahead log is truncated and the data is kept', async function () {
  const machine = this.bootMachine;
  await eventually(() => fs.statSync(`${machine.db}-wal`).size === 0, () => `the log holds ${fs.statSync(`${machine.db}-wal`).size} bytes`, 3000);
  assert.match(rel(machine, ['capability', 'list']), /spare/);
});
