const { Given, When, Then, After, BeforeAll, AfterAll } = require('@cucumber/cucumber');
const assert = require('assert');
const fs = require('fs');
const os = require('os');
const path = require('path');
const { spawn, spawnSync } = require('child_process');

let buildDir;
let relBinary;

BeforeAll({ timeout: 600000 }, function () {
  buildDir = fs.mkdtempSync(path.join(os.tmpdir(), 'rel-conc-bin-'));
  relBinary = path.join(buildDir, 'rel');
  const built = spawnSync('go', ['build', '-o', relBinary, './cmd/rel'], { encoding: 'utf8' });
  assert.strictEqual(built.status, 0, built.stderr);
});

AfterAll(function () {
  if (buildDir) fs.rmSync(buildDir, { recursive: true, force: true });
});

After(async function () {
  const world = this.concurrentWait;
  if (!world) return;
  if (world.releaseFile) {
    try { fs.writeFileSync(world.releaseFile, ''); } catch (_) {}
  }
  for (const child of world.children) {
    if (child.exitCode === null) {
      child.kill('SIGKILL');
    }
  }
  fs.rmSync(world.root, { recursive: true, force: true, maxRetries: 10, retryDelay: 200 });
});

function sqlExec(dbPath, sql, params = []) {
  const script = [
    'import json, sqlite3, sys',
    'db, q, raw = sys.argv[1], sys.argv[2], sys.argv[3]',
    'conn = sqlite3.connect(db, timeout=5)',
    'conn.row_factory = sqlite3.Row',
    'cur = conn.execute(q, json.loads(raw))',
    'rows = [dict(r) for r in cur.fetchall()] if cur.description else []',
    'conn.commit()',
    'conn.close()',
    'print(json.dumps(rows))',
  ].join('\n');
  const res = spawnSync('python3', ['-c', script, dbPath, sql, JSON.stringify(params)], { encoding: 'utf8' });
  assert.strictEqual(res.status, 0, `${res.stdout}${res.stderr}`);
  return JSON.parse(res.stdout.trim());
}

function rel(args, world) {
  const res = spawnSync(relBinary, args, { cwd: world.work, env: world.env, encoding: 'utf8', timeout: 30000 });
  assert.strictEqual(res.status, 0, `${res.stdout}${res.stderr}`);
  return res.stdout.trim();
}

function startMCP(world, extraArgs = []) {
  const child = spawn(relBinary, ['mcp', ...extraArgs], {
    cwd: world.work,
    env: world.env,
    stdio: ['pipe', 'pipe', 'pipe'],
  });
  world.children.push(child);
  const queue = [];
  const waiters = [];
  let buffer = '';
  child.stdout.on('data', (chunk) => {
    buffer += chunk.toString('utf8');
    let idx;
    while ((idx = buffer.indexOf('\n')) >= 0) {
      const line = buffer.slice(0, idx).trim();
      buffer = buffer.slice(idx + 1);
      if (!line) continue;
      const parsed = JSON.parse(line);
      if (waiters.length > 0) {
        waiters.shift().resolve(parsed);
      } else {
        queue.push(parsed);
      }
    }
  });
  return {
    child,
    send(msg) {
      child.stdin.write(`${JSON.stringify(msg)}\n`);
    },
    nextResponse(timeoutMs = 10000) {
      if (queue.length > 0) return Promise.resolve(queue.shift());
      return new Promise((resolve, reject) => {
        const timer = setTimeout(() => {
          const i = waiters.findIndex((w) => w.resolve === wrappedResolve);
          if (i >= 0) waiters.splice(i, 1);
          reject(new Error(`timed out after ${timeoutMs}ms waiting for MCP response`));
        }, timeoutMs);
        const wrappedResolve = (value) => {
          clearTimeout(timer);
          resolve(value);
        };
        waiters.push({ resolve: wrappedResolve });
      });
    },
    close() {
      child.stdin.end();
      return new Promise((resolve) => child.on('close', resolve));
    },
  };
}

function waitForFile(filePath, timeoutMs = 5000) {
  const deadline = Date.now() + timeoutMs;
  return new Promise((resolve, reject) => {
    const check = () => {
      if (fs.existsSync(filePath)) return resolve();
      if (Date.now() > deadline) return reject(new Error(`timed out waiting for ${filePath}`));
      setTimeout(check, 20);
    };
    check();
  });
}

function sleep(ms) {
  return new Promise((resolve) => setTimeout(resolve, ms));
}

Given('a concurrent tool server environment with a slow remote host stub', function () {
  const world = { children: [] };
  this.concurrentWait = world;
  world.root = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), 'rel-conc-')));
  for (const name of ['home', 'work', 'bin']) {
    world[name] = path.join(world.root, name);
    fs.mkdirSync(world[name]);
  }
  world.db = path.join(world.root, 'relajo.db');
  world.startedFile = path.join(world.root, 'ssh-started');
  world.releaseFile = path.join(world.root, 'ssh-release');

  const sshStub = path.join(world.bin, 'ssh');
  fs.writeFileSync(sshStub, [
    '#!/bin/sh',
    `touch "${world.startedFile}"`,
    `while [ ! -f "${world.releaseFile}" ] && [ -d "${world.root}" ]; do sleep 0.05; done`,
    'echo "[]"',
  ].join('\n') + '\n', { mode: 0o755 });

  const cfgDir = path.join(world.home, '.config', 'relajo');
  fs.mkdirSync(cfgDir, { recursive: true });
  fs.writeFileSync(
    path.join(cfgDir, 'config.toml'),
    `db = "${world.db}"\n[hosts.slow]\nssh = "stub@slow"\n[tiers.cheap]\nharness = "claude"\nmodel = "stub-model"\n`,
  );
  world.env = { HOME: world.home, PATH: `${world.bin}:/usr/bin:/bin` };

  rel(['capability', 'add', 'default', '--max', '2'], world);
  world.localJob = rel(['job', 'add', '--capability', 'default', '--cwd', world.work, '--', 'true'], world);
  world.remoteJob = rel(['job', 'add', '--capability', 'default', '--cwd', world.work, '--', 'true'], world);
  sqlExec(world.db, 'UPDATE jobs SET host = ? WHERE id = ?', ['slow', world.remoteJob]);
});

When('a slow remote status tool call is blocked in progress', { timeout: 15000 }, async function () {
  const world = this.concurrentWait;
  world.mcp = startMCP(world, ['--tool-timeout', '15s']);
  world.mcp.send({
    jsonrpc: '2.0',
    id: 1,
    method: 'tools/call',
    params: { name: 'relajo_status', arguments: { id: world.remoteJob } },
  });
  await waitForFile(world.startedFile, 5000);
});

Then('a second independent status tool call completes before the slow call is released', { timeout: 15000 }, async function () {
  const world = this.concurrentWait;
  world.mcp.send({
    jsonrpc: '2.0',
    id: 2,
    method: 'tools/call',
    params: { name: 'relajo_status', arguments: { id: world.localJob } },
  });
  const reply = await world.mcp.nextResponse(5000);
  assert.strictEqual(reply.id, 2, JSON.stringify(reply));
  assert.strictEqual(reply.result.isError, false, JSON.stringify(reply));
  assert.ok(!fs.existsSync(world.releaseFile), 'slow call was released prematurely');
});

Then('releasing the slow call returns its valid response on the same stream', { timeout: 15000 }, async function () {
  const world = this.concurrentWait;
  fs.writeFileSync(world.releaseFile, '');
  const reply = await world.mcp.nextResponse(5000);
  assert.strictEqual(reply.id, 1, JSON.stringify(reply));
  assert.ok(reply.result && Array.isArray(reply.result.content), JSON.stringify(reply));
  await world.mcp.close();
});

When('a slow remote status tool call exceeds the configured tool timeout', { timeout: 15000 }, async function () {
  const world = this.concurrentWait;
  world.mcp = startMCP(world, ['--tool-timeout', '300ms']);
  world.mcp.send({
    jsonrpc: '2.0',
    id: 1,
    method: 'tools/call',
    params: { name: 'relajo_status', arguments: { id: world.remoteJob } },
  });
  world.timeoutReply = await world.mcp.nextResponse(5000);
});

Then('the timed out call returns a timeout error', function () {
  const reply = this.concurrentWait.timeoutReply;
  assert.strictEqual(reply.id, 1, JSON.stringify(reply));
  assert.strictEqual(reply.result.isError, true, JSON.stringify(reply));
  assert.match(reply.result.content[0].text, /timed out/i);
});

Then('a subsequent independent tool call still succeeds on the same server', { timeout: 15000 }, async function () {
  const world = this.concurrentWait;
  world.mcp.send({
    jsonrpc: '2.0',
    id: 2,
    method: 'tools/call',
    params: { name: 'relajo_status', arguments: { id: world.localJob } },
  });
  const reply = await world.mcp.nextResponse(5000);
  assert.strictEqual(reply.id, 2, JSON.stringify(reply));
  assert.strictEqual(reply.result.isError, false, JSON.stringify(reply));
  fs.writeFileSync(world.releaseFile, '');
  await world.mcp.close();
});

When('waiting on a local job with an expired lease and an unconfigured remote job times out', { timeout: 15000 }, function () {
  const world = this.concurrentWait;
  world.expiredLocal = rel(['job', 'add', '--capability', 'default', '--cwd', world.work, '--', 'true'], world);
  world.unconfiguredRemote = rel(['job', 'add', '--capability', 'default', '--cwd', world.work, '--', 'true'], world);
  const past = Math.floor(Date.now() / 1000) - 600;
  sqlExec(world.db, 'UPDATE jobs SET status = ?, lease_expires_at = ? WHERE id = ?', ['running', past, world.expiredLocal]);
  sqlExec(world.db, 'UPDATE jobs SET host = ?, wait_reason = ? WHERE id = ?', ['missing-host', '', world.unconfiguredRemote]);
  world.waitOutput = rel(['job', 'wait', world.expiredLocal, world.unconfiguredRemote, '--timeout', '500ms'], world);
  assert.match(world.waitOutput, /timed out after 500ms/);
});

Then('the expired local job remains running and the remote job has no wait reason', function () {
  const world = this.concurrentWait;
  const localRow = sqlExec(world.db, 'SELECT status FROM jobs WHERE id = ?', [world.expiredLocal])[0];
  assert.strictEqual(localRow.status, 'running');
  const remoteRow = sqlExec(world.db, 'SELECT wait_reason FROM jobs WHERE id = ?', [world.unconfiguredRemote])[0];
  assert.strictEqual(remoteRow.wait_reason, '');
});

Then('waiting on a running local job returns promptly when the job ends', { timeout: 15000 }, async function () {
  const world = this.concurrentWait;
  const jobId = rel(['job', 'add', '--capability', 'default', '--cwd', world.work, '--', 'true'], world);
  const future = Math.floor(Date.now() / 1000) + 600;
  sqlExec(world.db, 'UPDATE jobs SET status = ?, lease_expires_at = ? WHERE id = ?', ['running', future, jobId]);

  const child = spawn(relBinary, ['job', 'wait', jobId, '--timeout', '10s'], {
    cwd: world.work,
    env: world.env,
    stdio: ['ignore', 'pipe', 'pipe'],
  });
  world.children.push(child);
  let output = '';
  child.stdout.on('data', (chunk) => { output += chunk.toString('utf8'); });
  const closed = new Promise((resolve) => child.on('close', (code) => resolve(code)));

  await sleep(120);
  const stopAt = Date.now();
  rel(['job', 'stop', jobId], world);
  const code = await closed;
  const elapsed = Date.now() - stopAt;
  assert.strictEqual(code, 0, output);
  assert.match(output, /status=failed/);
  assert.match(output, /stopped/);
  assert.ok(elapsed < 1000, `wait took ${elapsed}ms after job stop`);
});
