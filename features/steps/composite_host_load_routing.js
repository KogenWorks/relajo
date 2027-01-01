const { Given, When, Then, After, BeforeAll, AfterAll } = require('@cucumber/cucumber');
const assert = require('assert');
const fs = require('fs');
const os = require('os');
const path = require('path');
const { spawnSync } = require('child_process');
const { DatabaseSync } = require('node:sqlite');

const gib = 1024 * 1024 * 1024;
const mib = 1024 * 1024;

let buildDir;
let relBinary;

BeforeAll({ timeout: 600000 }, function () {
  buildDir = fs.mkdtempSync(path.join(os.tmpdir(), 'rel-routing-bin-'));
  relBinary = path.join(buildDir, 'rel');
  const built = spawnSync('go', ['build', '-o', relBinary, './cmd/rel'], { encoding: 'utf8' });
  assert.strictEqual(built.status, 0, built.stderr);
});

AfterAll(function () {
  fs.rmSync(buildDir, { recursive: true, force: true });
});

After(function () {
  if (!this.hostRouting) return;
  fs.rmSync(this.hostRouting.root, { recursive: true, force: true, maxRetries: 20, retryDelay: 100 });
});

function createEnv(hosts) {
  const root = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), 'rel-routing-')));
  const home = path.join(root, 'home');
  const bin = path.join(root, 'bin');
  const db = path.join(root, 'relajo.db');
  const sshLog = path.join(root, 'ssh.log');
  const probesFile = path.join(root, 'probes.json');
  fs.mkdirSync(path.join(home, '.config', 'relajo'), { recursive: true });
  fs.mkdirSync(bin);
  fs.writeFileSync(probesFile, '{}');
  fs.writeFileSync(sshLog, '');

  const sshScript = `#!${process.execPath}
const fs = require('fs');
const args = process.argv.slice(2);
const dest = args[args.length - 2];
const cmd = args[args.length - 1];
fs.appendFileSync(${JSON.stringify(sshLog)}, JSON.stringify({ dest, cmd }) + '\\n');
if (cmd.includes('fleet') && cmd.includes('--local')) {
  const probes = JSON.parse(fs.readFileSync(${JSON.stringify(probesFile)}, 'utf8'));
  const entry = probes[dest];
  if (!entry) {
    process.stderr.write('no probe fixture for ' + dest + '\\n');
    process.exit(1);
  }
  process.stdout.write(JSON.stringify(entry) + '\\n');
  process.exit(0);
}
if (cmd.includes('job') && cmd.includes('add')) {
  const id = 'job-' + dest + '-' + Date.now();
  process.stdout.write(id + '\\n');
  process.exit(0);
}
process.stderr.write('unexpected ssh command: ' + cmd + '\\n');
process.exit(1);
`;
  fs.writeFileSync(path.join(bin, 'ssh'), sshScript, { mode: 0o755 });

  let config = `db = ${JSON.stringify(db)}\n`;
  for (const h of hosts) {
    config += `\n[hosts.${h.name}]\nssh = ${JSON.stringify(h.ssh)}\ncapabilities = [${h.capabilities.map((c) => JSON.stringify(c)).join(', ')}]\n`;
  }
  fs.writeFileSync(path.join(home, '.config', 'relajo', 'config.toml'), config);

  const env = { HOME: home, PATH: `${bin}:/usr/bin:/bin` };
  const init = spawnSync(relBinary, ['job', 'list'], { cwd: root, env, encoding: 'utf8', timeout: 30000 });
  assert.strictEqual(init.status, 0, init.stderr);

  return { root, db, sshLog, probesFile, env, configPath: path.join(home, '.config', 'relajo', 'config.toml'), hosts, jobCount: 0, lastResult: null, lastDispatchedHost: null };
}

function appendHost(world, host) {
  world.hosts.push(host);
  const block = `\n[hosts.${host.name}]\nssh = ${JSON.stringify(host.ssh)}\ncapabilities = [${host.capabilities.map((c) => JSON.stringify(c)).join(', ')}]\n`;
  fs.appendFileSync(world.configPath, block);
}

function seedSnapshot(world, snap) {
  const db = new DatabaseSync(world.db);
  try {
    db.prepare(`
      INSERT INTO host_snapshots (
        host, os, arch, cpu_cores, total_memory_bytes, free_memory_bytes,
        free_disk_bytes, load_average, active_workers, rtt_millis,
        agent_clis_json, runtimes_json, probed_at
      ) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, '[]', '[]', ?)
      ON CONFLICT(host) DO UPDATE SET
        os = excluded.os,
        arch = excluded.arch,
        cpu_cores = excluded.cpu_cores,
        total_memory_bytes = excluded.total_memory_bytes,
        free_memory_bytes = excluded.free_memory_bytes,
        free_disk_bytes = excluded.free_disk_bytes,
        load_average = excluded.load_average,
        active_workers = excluded.active_workers,
        rtt_millis = excluded.rtt_millis,
        probed_at = excluded.probed_at
    `).run(
      snap.host,
      snap.os,
      snap.arch,
      snap.cpu_cores,
      snap.total_memory_bytes,
      snap.free_memory_bytes,
      snap.free_disk_bytes,
      snap.load_average,
      snap.active_workers,
      snap.rtt_millis,
      snap.probed_at,
    );
  } finally {
    db.close();
  }
}

function readSSHLog(world) {
  const raw = fs.readFileSync(world.sshLog, 'utf8').trim();
  if (!raw) return [];
  return raw.split('\n').map((line) => JSON.parse(line));
}

Given('two remote hosts {string} and {string} advertising capability {string}', function (first, second, capability) {
  this.hostRouting = createEnv([
    { name: first, ssh: first, capabilities: [capability] },
    { name: second, ssh: second, capabilities: [capability] },
  ]);
});

Given('remote host {string} advertising capability {string} and remote host {string} advertising capability {string}', function (first, cap1, second, cap2) {
  this.hostRouting = createEnv([
    { name: first, ssh: first, capabilities: [cap1] },
    { name: second, ssh: second, capabilities: [cap2] },
  ]);
});

Given('remote host {string} advertising capability {string}', function (name, capability) {
  appendHost(this.hostRouting, { name, ssh: name, capabilities: [capability] });
});

Given('cached host snapshot for {string} has {int} active workers, load {float} on {int} cores, {int} GiB total memory, {int} MiB free memory, and {int} ms RTT',
  function (host, workers, load, cores, totalGiB, freeMiB, rttMs) {
    seedSnapshot(this.hostRouting, {
      host,
      os: 'linux',
      arch: 'amd64',
      cpu_cores: cores,
      total_memory_bytes: totalGiB * gib,
      free_memory_bytes: freeMiB * mib,
      free_disk_bytes: 100 * gib,
      load_average: load,
      active_workers: workers,
      rtt_millis: rttMs,
      probed_at: Math.floor(Date.now() / 1000),
    });
  });

Given('cached host snapshot for {string} has {int} active workers, load {float} on {int} cores, {int} GiB total memory, {int} GiB free memory, and {int} ms RTT',
  function (host, workers, load, cores, totalGiB, freeGiB, rttMs) {
    seedSnapshot(this.hostRouting, {
      host,
      os: 'linux',
      arch: 'amd64',
      cpu_cores: cores,
      total_memory_bytes: totalGiB * gib,
      free_memory_bytes: freeGiB * gib,
      free_disk_bytes: 100 * gib,
      load_average: load,
      active_workers: workers,
      rtt_millis: rttMs,
      probed_at: Math.floor(Date.now() / 1000),
    });
  });

Given('stale cached snapshots exist for {string} and {string}', function (first, second) {
  const staleAt = Math.floor(Date.now() / 1000) - 3600;
  for (const host of [first, second]) {
    seedSnapshot(this.hostRouting, {
      host,
      os: 'linux',
      arch: 'amd64',
      cpu_cores: 8,
      total_memory_bytes: 8 * gib,
      free_memory_bytes: 4 * gib,
      free_disk_bytes: 100 * gib,
      load_average: 1.0,
      active_workers: 1,
      rtt_millis: 10,
      probed_at: staleAt,
    });
  }
});

Given('live SSH probes report {string} saturated and {string} healthy', function (saturated, healthy) {
  const probes = {
    [saturated]: {
      type: 'host',
      name: saturated,
      location: 'local',
      reachable: true,
      capabilities: [],
      os: 'linux',
      arch: 'amd64',
      cpu_cores: 8,
      total_memory_bytes: 8 * gib,
      free_memory_bytes: 56 * mib,
      load_average: 9.5,
      active_workers: 12,
    },
    [healthy]: {
      type: 'host',
      name: healthy,
      location: 'local',
      reachable: true,
      capabilities: [],
      os: 'linux',
      arch: 'amd64',
      cpu_cores: 8,
      total_memory_bytes: 8 * gib,
      free_memory_bytes: 5 * gib,
      load_average: 1.2,
      active_workers: 2,
    },
  };
  fs.writeFileSync(this.hostRouting.probesFile, JSON.stringify(probes));
});

When('a job requiring capability {string} is dispatched', function (capability) {
  this.hostRouting.jobCount += 1;
  const result = spawnSync(
    relBinary,
    ['job', 'add', '--capability', capability, '--', 'echo', 'task-' + this.hostRouting.jobCount],
    { cwd: this.hostRouting.root, env: this.hostRouting.env, encoding: 'utf8', timeout: 30000 },
  );
  assert.strictEqual(result.status, 0, result.stderr || result.stdout);
  const dispatches = readSSHLog(this.hostRouting).filter((entry) => entry.cmd.includes('job') && entry.cmd.includes('add'));
  this.hostRouting.lastDispatchedHost = dispatches[dispatches.length - 1]?.dest ?? null;
});

When('another job requiring capability {string} is dispatched', function (capability) {
  this.hostRouting.jobCount += 1;
  const result = spawnSync(
    relBinary,
    ['job', 'add', '--capability', capability, '--', 'echo', 'task-' + this.hostRouting.jobCount],
    { cwd: this.hostRouting.root, env: this.hostRouting.env, encoding: 'utf8', timeout: 30000 },
  );
  assert.strictEqual(result.status, 0, result.stderr || result.stdout);
  const dispatches = readSSHLog(this.hostRouting).filter((entry) => entry.cmd.includes('job') && entry.cmd.includes('add'));
  this.hostRouting.lastDispatchedHost = dispatches[dispatches.length - 1]?.dest ?? null;
});

Then('the job is dispatched to host {string}', function (expected) {
  assert.strictEqual(this.hostRouting.lastDispatchedHost, expected);
});

Then('no synchronous SSH host probe is executed', function () {
  const probes = readSSHLog(this.hostRouting).filter((entry) => entry.cmd.includes('fleet') && entry.cmd.includes('--local'));
  assert.strictEqual(probes.length, 0, `expected 0 SSH host probes, got ${JSON.stringify(probes)}`);
});

Then('{int} SSH host probes are executed', function (expected) {
  const probes = readSSHLog(this.hostRouting).filter((entry) => entry.cmd.includes('fleet') && entry.cmd.includes('--local'));
  assert.strictEqual(probes.length, expected, `expected ${expected} SSH host probes, got ${JSON.stringify(probes)}`);
});

Then('host {string} is never contacted over SSH', function (host) {
  const hits = readSSHLog(this.hostRouting).filter((entry) => entry.dest === host);
  assert.strictEqual(hits.length, 0, `expected host ${host} never contacted, got ${JSON.stringify(hits)}`);
});
