const { Given, When, Then, After, BeforeAll, AfterAll } = require('@cucumber/cucumber');
const assert = require('assert');
const fs = require('fs');
const os = require('os');
const path = require('path');
const { spawn, spawnSync } = require('child_process');

let buildDir;
let builtRelBinary;

BeforeAll({ timeout: 600000 }, function () {
  buildDir = fs.mkdtempSync(path.join(os.tmpdir(), 'rel-reload-bin-'));
  builtRelBinary = path.join(buildDir, 'rel');
  const built = spawnSync('go', ['build', '-o', builtRelBinary, './cmd/rel'], { encoding: 'utf8' });
  assert.strictEqual(built.status, 0, built.stderr);
});

AfterAll(function () {
  if (buildDir) fs.rmSync(buildDir, { recursive: true, force: true });
});

After(function () {
  const world = this.mcpConfigReloadAndStaleBinary;
  if (!world) return;
  for (const child of world.children) {
    if (child.exitCode === null) {
      child.kill('SIGKILL');
    }
  }
  fs.rmSync(world.root, { recursive: true, force: true, maxRetries: 10, retryDelay: 200 });
});

function startMCP(world) {
  const child = spawn(world.relBinary, ['mcp'], {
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

function callTool(world, id, name, args = {}) {
  world.mcp.send({
    jsonrpc: '2.0',
    id,
    method: 'tools/call',
    params: { name, arguments: args },
  });
  return world.mcp.nextResponse(10000);
}

Given('a running rel mcp server with an initial config and binary', async function () {
  const world = { children: [] };
  this.mcpConfigReloadAndStaleBinary = world;
  world.root = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), 'rel-reload-')));
  world.home = path.join(world.root, 'home');
  world.work = path.join(world.root, 'work');
  world.bin = path.join(world.root, 'bin');
  fs.mkdirSync(world.home);
  fs.mkdirSync(world.work);
  fs.mkdirSync(world.bin);

  world.relBinary = path.join(world.bin, 'rel');
  fs.copyFileSync(builtRelBinary, world.relBinary);
  fs.chmodSync(world.relBinary, 0o755);
  world.baseTime = new Date(Date.now() - 10000);
  fs.utimesSync(world.relBinary, world.baseTime, world.baseTime);

  world.db = path.join(world.root, 'relajo.db');
  const cfgDir = path.join(world.home, '.config', 'relajo');
  fs.mkdirSync(cfgDir, { recursive: true });
  world.cfgPath = path.join(cfgDir, 'config.toml');
  fs.writeFileSync(
    world.cfgPath,
    `db = "${world.db}"\n[tiers.cheap]\nharness = "claude"\nmodel = "model-a"\n`,
  );
  fs.utimesSync(world.cfgPath, world.baseTime, world.baseTime);

  world.env = { HOME: world.home, PATH: `${world.bin}:/usr/bin:/bin` };
  const addCap = spawnSync(world.relBinary, ['capability', 'add', 'claude', '--max', '2'], {
    cwd: world.work,
    env: world.env,
    encoding: 'utf8',
    timeout: 30000,
  });
  assert.strictEqual(addCap.status, 0, `${addCap.stdout}${addCap.stderr}`);

  world.mcp = startMCP(world);
  const initReply = await callTool(world, 1, 'relajo_sessions', {});
  assert.strictEqual(initReply.result.isError, false, JSON.stringify(initReply));
  assert.strictEqual(initReply.result.content[0].text, 'no sessions found');
});

When('I add a new tier to the config file while rel mcp is running', function () {
  const world = this.mcpConfigReloadAndStaleBinary;
  const updated = new Date(world.baseTime.getTime() + 5000);
  fs.writeFileSync(
    world.cfgPath,
    `db = "${world.db}"\n[tiers.cheap]\nharness = "claude"\nmodel = "model-a"\n[tiers.fresh]\nharness = "claude"\nmodel = "model-b"\neffort = "medium"\n`,
  );
  fs.utimesSync(world.cfgPath, updated, updated);
});

When('I call relajo_spawn with that new tier without restarting rel mcp', async function () {
  const world = this.mcpConfigReloadAndStaleBinary;
  world.reply = await callTool(world, 2, 'relajo_spawn', {
    task: 'verify reloaded tier',
    tier: 'fresh',
    cwd: world.work,
  });
  await world.mcp.close();
});

Then('relajo_spawn queues a job using the newly added tier without a binary warning', function () {
  const world = this.mcpConfigReloadAndStaleBinary;
  assert.strictEqual(world.reply.result.isError, false, JSON.stringify(world.reply));
  const text = world.reply.result.content[0].text;
  assert.doesNotMatch(text, /binary was updated/);
  const jobId = text.split(/\s+/)[0];
  assert.match(jobId, /^job-/);
  const list = spawnSync(world.relBinary, ['job', 'list', '--json'], {
    cwd: world.work,
    env: world.env,
    encoding: 'utf8',
    timeout: 30000,
  });
  assert.strictEqual(list.status, 0, `${list.stdout}${list.stderr}`);
  const jobs = JSON.parse(list.stdout);
  const found = jobs.find((j) => j.id === jobId);
  assert.ok(found, `expected job ${jobId} in ${list.stdout}`);
  assert.strictEqual(found.tier, 'fresh');
});

When('I replace the rel executable on disk with a newer copy while rel mcp is running', function () {
  const world = this.mcpConfigReloadAndStaleBinary;
  const staged = `${world.relBinary}.next`;
  const updated = new Date(world.baseTime.getTime() + 10000);
  fs.copyFileSync(builtRelBinary, staged);
  fs.chmodSync(staged, 0o755);
  fs.utimesSync(staged, updated, updated);
  fs.renameSync(staged, world.relBinary);
});

When('I call relajo_sessions without restarting rel mcp', async function () {
  const world = this.mcpConfigReloadAndStaleBinary;
  world.reply = await callTool(world, 2, 'relajo_sessions', {});
  await world.mcp.close();
});

Then('the response includes a one-line notice that the binary was updated and a restart is needed', function () {
  const world = this.mcpConfigReloadAndStaleBinary;
  assert.strictEqual(world.reply.result.isError, false, JSON.stringify(world.reply));
  const lines = world.reply.result.content[0].text.split('\n');
  assert.strictEqual(lines.length, 2, `expected 2 lines, got ${JSON.stringify(lines)}`);
  assert.strictEqual(lines[0], 'no sessions found');
  assert.match(lines[1], /updated/i);
  assert.match(lines[1], /restart/i);
});

When('I call relajo_sessions without modifying the config or binary', async function () {
  const world = this.mcpConfigReloadAndStaleBinary;
  world.reply = await callTool(world, 2, 'relajo_sessions', {});
  await world.mcp.close();
});

Then('the response matches the unchanged output with no binary warning', function () {
  const world = this.mcpConfigReloadAndStaleBinary;
  assert.strictEqual(world.reply.result.isError, false, JSON.stringify(world.reply));
  assert.strictEqual(world.reply.result.content[0].text, 'no sessions found');
});
