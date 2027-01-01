const { Given, When, Then, After, BeforeAll, AfterAll } = require('@cucumber/cucumber');
const assert = require('assert');
const fs = require('fs');
const os = require('os');
const path = require('path');
const { spawn, spawnSync } = require('child_process');

let buildDir;
let relBinary;

BeforeAll({ timeout: 600000 }, function () {
  buildDir = fs.mkdtempSync(path.join(os.tmpdir(), 'rel-wait-to-bin-'));
  relBinary = path.join(buildDir, 'rel');
  const built = spawnSync('go', ['build', '-o', relBinary, './cmd/rel'], { encoding: 'utf8' });
  assert.strictEqual(built.status, 0, built.stderr);
});

AfterAll(function () {
  if (buildDir) fs.rmSync(buildDir, { recursive: true, force: true });
});

After(function () {
  const world = this.mcpWaitTimeoutOverride;
  if (!world) return;
  if (world.releaseFile) {
    try { fs.writeFileSync(world.releaseFile, ''); } catch (_) {}
  }
  for (const timer of world.timers) {
    clearTimeout(timer);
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

Given('an MCP wait timeout test environment with a 250ms default tool timeout', function () {
  const world = { children: [], timers: [] };
  this.mcpWaitTimeoutOverride = world;
  world.root = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), 'rel-wait-to-')));
  for (const name of ['home', 'work', 'bin']) {
    world[name] = path.join(world.root, name);
    fs.mkdirSync(world[name]);
  }
  world.db = path.join(world.root, 'relajo.db');
  world.releaseFile = path.join(world.root, 'ssh-release');

  const sshStub = path.join(world.bin, 'ssh');
  fs.writeFileSync(sshStub, [
    '#!/bin/sh',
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
  world.mcp = startMCP(world, ['--tool-timeout', '250ms']);
});

When('relajo_wait is called with a 700ms wait on a job that finishes after 400ms', { timeout: 15000 }, async function () {
  const world = this.mcpWaitTimeoutOverride;
  world.jobId = rel(['job', 'add', '--capability', 'default', '--cwd', world.work, '--', 'true'], world);
  const future = Math.floor(Date.now() / 1000) + 600;
  sqlExec(world.db, 'UPDATE jobs SET status = ?, lease_expires_at = ? WHERE id = ?', ['running', future, world.jobId]);

  const timer = setTimeout(() => {
    const now = Math.floor(Date.now() / 1000);
    sqlExec(
      world.db,
      'UPDATE jobs SET status = ?, exit_code = ?, result = ?, finished_at = ? WHERE id = ?',
      ['finished', 0, 'completed-after-default-timeout', now, world.jobId],
    );
  }, 400);
  world.timers.push(timer);

  const startedAt = Date.now();
  world.mcp.send({
    jsonrpc: '2.0',
    id: 1,
    method: 'tools/call',
    params: { name: 'relajo_wait', arguments: { id: world.jobId, timeout: '700ms' } },
  });
  world.reply = await world.mcp.nextResponse(5000);
  world.elapsedMs = Date.now() - startedAt;
  await world.mcp.close();
});

Then('relajo_wait returns the completed job result without a timeout error', function () {
  const world = this.mcpWaitTimeoutOverride;
  assert.strictEqual(world.reply.id, 1, JSON.stringify(world.reply));
  assert.strictEqual(world.reply.result.isError, false, JSON.stringify(world.reply));
  const text = world.reply.result.content[0].text;
  assert.match(text, /status=finished/);
  assert.match(text, /completed-after-default-timeout/);
  assert.doesNotMatch(text, /timed out after 250ms/);
  assert.ok(world.elapsedMs >= 350, `expected wait >= 350ms, got ${world.elapsedMs}ms`);
});

When('relajo_wait is called with a 600ms wait on a job that stays running', { timeout: 15000 }, async function () {
  const world = this.mcpWaitTimeoutOverride;
  world.jobId = rel(['job', 'add', '--capability', 'default', '--cwd', world.work, '--', 'true'], world);
  const future = Math.floor(Date.now() / 1000) + 600;
  sqlExec(world.db, 'UPDATE jobs SET status = ?, lease_expires_at = ? WHERE id = ?', ['running', future, world.jobId]);

  const startedAt = Date.now();
  world.mcp.send({
    jsonrpc: '2.0',
    id: 1,
    method: 'tools/call',
    params: { name: 'relajo_wait', arguments: { id: world.jobId, timeout: '600ms' } },
  });
  world.reply = await world.mcp.nextResponse(5000);
  world.elapsedMs = Date.now() - startedAt;
  await world.mcp.close();
});

Then('relajo_wait returns a clean still-running timeout status after the requested wait', function () {
  const world = this.mcpWaitTimeoutOverride;
  assert.strictEqual(world.reply.id, 1, JSON.stringify(world.reply));
  assert.strictEqual(world.reply.result.isError, false, JSON.stringify(world.reply));
  const text = world.reply.result.content[0].text;
  assert.match(text, /timed out after 600ms/);
  assert.match(text, new RegExp(`still pending: ${world.jobId}`));
  assert.match(text, /status=running/);
  assert.ok(world.elapsedMs >= 550, `expected wait >= 550ms, got ${world.elapsedMs}ms`);
});

When('relajo_status is called on a slow remote job that ignores cancellation', { timeout: 15000 }, async function () {
  const world = this.mcpWaitTimeoutOverride;
  world.remoteJobId = rel(['job', 'add', '--capability', 'default', '--cwd', world.work, '--', 'true'], world);
  sqlExec(world.db, 'UPDATE jobs SET host = ? WHERE id = ?', ['slow', world.remoteJobId]);

  world.mcp.send({
    jsonrpc: '2.0',
    id: 1,
    method: 'tools/call',
    params: { name: 'relajo_status', arguments: { id: world.remoteJobId } },
  });
  world.reply = await world.mcp.nextResponse(5000);
  fs.writeFileSync(world.releaseFile, '');
  await world.mcp.close();
});

Then('relajo_status fails with a tool timeout error at the default tool timeout', function () {
  const world = this.mcpWaitTimeoutOverride;
  assert.strictEqual(world.reply.id, 1, JSON.stringify(world.reply));
  assert.strictEqual(world.reply.result.isError, true, JSON.stringify(world.reply));
  assert.match(world.reply.result.content[0].text, /tool "relajo_status" timed out after 250ms/);
});
