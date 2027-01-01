const { Given, When, Then, After, BeforeAll, AfterAll } = require('@cucumber/cucumber');
const assert = require('assert');
const fs = require('fs');
const os = require('os');
const path = require('path');
const { spawn, spawnSync } = require('child_process');

let briefBuildDir;
let briefRelBinary;

BeforeAll({ timeout: 600000 }, function () {
  briefBuildDir = fs.mkdtempSync(path.join(os.tmpdir(), 'rel-brief-bin-'));
  briefRelBinary = path.join(briefBuildDir, 'rel');
  const built = spawnSync('go', ['build', '-o', briefRelBinary, './cmd/rel'], { encoding: 'utf8' });
  assert.strictEqual(built.status, 0, built.stderr);
});

AfterAll(function () {
  if (briefBuildDir) fs.rmSync(briefBuildDir, { recursive: true, force: true });
});

After(function () {
  const world = this.fileBackedBriefs;
  if (!world) return;
  for (const child of world.children) {
    if (child.exitCode === null) {
      child.kill('SIGKILL');
    }
  }
  fs.rmSync(world.root, { recursive: true, force: true, maxRetries: 10, retryDelay: 200 });
});

function initBriefWorld(ctx, fakeScript) {
  const root = fs.mkdtempSync(path.join(os.tmpdir(), 'rel-brief-'));
  const work = path.join(root, 'work');
  const home = path.join(root, 'home');
  const binDir = path.join(root, 'bin');
  const dbPath = path.join(root, 'rel.db');
  const configDir = path.join(home, '.config', 'relajo');
  const configPath = path.join(configDir, 'config.toml');
  const recordPath = path.join(root, 'record.json');
  fs.mkdirSync(work, { recursive: true });
  fs.mkdirSync(configDir, { recursive: true });
  fs.mkdirSync(binDir, { recursive: true });
  const fakeClaude = path.join(binDir, 'claude');
  fs.writeFileSync(fakeClaude, fakeScript, { mode: 0o755 });
  fs.writeFileSync(configPath, [
    '[capabilities]',
    'local = 2',
    '',
    '[tiers.cheap]',
    'harness = "claude"',
    'model = "haiku"',
    'capability = "local"',
    '',
  ].join('\n'));
  const env = {
    ...process.env,
    HOME: home,
    PATH: `${binDir}:${process.env.PATH || ''}`,
    RELAJO_DB: dbPath,
    BRIEF_RECORD_PATH: recordPath,
  };
  ctx.fileBackedBriefs = {
    root,
    work,
    home,
    dbPath,
    configPath,
    recordPath,
    env,
    children: [],
    briefContent: '',
    jobId: '',
    waitText: '',
    statusText: '',
  };
  return ctx.fileBackedBriefs;
}

function callBriefMCP(world, name, args) {
  return new Promise((resolve, reject) => {
    const child = spawn(briefRelBinary, ['--db', world.dbPath, 'mcp'], {
      cwd: world.work,
      env: world.env,
      stdio: ['pipe', 'pipe', 'pipe'],
    });
    world.children.push(child);
    let buffer = '';
    const timer = setTimeout(() => {
      child.kill('SIGKILL');
      reject(new Error(`MCP ${name} call timed out`));
    }, 20000);
    child.stdout.on('data', (chunk) => {
      buffer += chunk.toString('utf8');
      let idx;
      while ((idx = buffer.indexOf('\n')) >= 0) {
        const line = buffer.slice(0, idx).trim();
        buffer = buffer.slice(idx + 1);
        if (!line) continue;
        let msg;
        try {
          msg = JSON.parse(line);
        } catch (err) {
          clearTimeout(timer);
          child.kill('SIGKILL');
          reject(new Error(`invalid MCP JSON: ${line}`));
          return;
        }
        if (msg.id === 2) {
          clearTimeout(timer);
          child.stdin.end();
          child.kill('SIGTERM');
          resolve(msg);
          return;
        }
      }
    });
    child.on('error', (err) => {
      clearTimeout(timer);
      reject(err);
    });
    child.stdin.write(JSON.stringify({
      jsonrpc: '2.0',
      id: 1,
      method: 'initialize',
      params: { protocolVersion: '2024-11-05', capabilities: {}, clientInfo: { name: 'test', version: '1' } },
    }) + '\n');
    child.stdin.write(JSON.stringify({
      jsonrpc: '2.0',
      id: 2,
      method: 'tools/call',
      params: { name, arguments: args },
    }) + '\n');
  });
}

function extractField(text, name) {
  const re = new RegExp(`(?:^|\\s)${name}=([^\\s]+)`);
  const match = text.match(re);
  return match ? match[1] : '';
}

const recorderClaudeScript = `#!/usr/bin/env python3
import json, os, sys
record = {
    "prompt": sys.argv[-1],
    "STUDIO_TOKEN": os.environ.get("STUDIO_TOKEN", ""),
    "WORKER_MODE": os.environ.get("WORKER_MODE", ""),
}
with open(os.environ["BRIEF_RECORD_PATH"], "w", encoding="utf-8") as f:
    json.dump(record, f)
print(json.dumps({"type": "result", "result": "ok"}))
`;

const loudFailClaudeScript = `#!/usr/bin/env python3
import sys
sys.stdout.write("A" * 3200)
sys.stdout.flush()
sys.stderr.write("stderr-details-line")
sys.stderr.flush()
sys.exit(7)
`;

Given('a relajo workspace with a fake claude worker that records prompt and environment', function () {
  initBriefWorld(this, recorderClaudeScript);
});

Given('a relajo workspace with a fake claude worker that emits long output, stderr, and exits 7', function () {
  initBriefWorld(this, loudFailClaudeScript);
});

When('relajo_spawn is called with a brief_file containing quotes, dollar signs, backticks, newlines, and a leading dash', async function () {
  const world = this.fileBackedBriefs;
  world.briefContent = "--leading-flag\n'single' \"double\" $STUDIO_TOKEN `uname -a`; && ||\n";
  const briefPath = path.join(world.work, 'brief.txt');
  fs.writeFileSync(briefPath, world.briefContent, 'utf8');
  const resp = await callBriefMCP(world, 'relajo_spawn', { brief_file: briefPath, cwd: world.work });
  assert.ok(!resp.result.isError, resp.result.content[0].text);
  world.jobId = resp.result.content[0].text.split('\n')[0].trim();
});

When('relajo_spawn is called with custom env variables STUDIO_TOKEN and WORKER_MODE', async function () {
  const world = this.fileBackedBriefs;
  const resp = await callBriefMCP(world, 'relajo_spawn', {
    task: 'check env',
    cwd: world.work,
    env: { STUDIO_TOKEN: 'studio-abc-123', WORKER_MODE: 'long-run' },
  });
  assert.ok(!resp.result.isError, resp.result.content[0].text);
  world.jobId = resp.result.content[0].text.split('\n')[0].trim();
});

When('relajo_spawn is called with timeout 60m', async function () {
  const world = this.fileBackedBriefs;
  const resp = await callBriefMCP(world, 'relajo_spawn', {
    task: 'long job',
    cwd: world.work,
    timeout: '60m',
  });
  assert.ok(!resp.result.isError, resp.result.content[0].text);
  world.jobId = resp.result.content[0].text.split('\n')[0].trim();
});

When('relajo_spawn is called with a task', async function () {
  const world = this.fileBackedBriefs;
  const resp = await callBriefMCP(world, 'relajo_spawn', { task: 'emit loud failure', cwd: world.work });
  assert.ok(!resp.result.isError, resp.result.content[0].text);
  world.jobId = resp.result.content[0].text.split('\n')[0].trim();
});

When('the spawned job finishes', { timeout: 25000 }, async function () {
  const world = this.fileBackedBriefs;
  const resp = await callBriefMCP(world, 'relajo_wait', { id: world.jobId, timeout: '15s' });
  assert.ok(!resp.result.isError, resp.result.content[0].text);
  world.waitText = resp.result.content[0].text;
});

When('the spawned job runs and finishes', { timeout: 25000 }, async function () {
  const world = this.fileBackedBriefs;
  const resp = await callBriefMCP(world, 'relajo_wait', { id: world.jobId, timeout: '15s' });
  assert.ok(!resp.result.isError, resp.result.content[0].text);
  world.waitText = resp.result.content[0].text;
});

When('the coordinator calls relajo_wait and relajo_status for the job', { timeout: 25000 }, async function () {
  const world = this.fileBackedBriefs;
  const waitResp = await callBriefMCP(world, 'relajo_wait', { id: world.jobId, timeout: '15s' });
  assert.ok(!waitResp.result.isError, waitResp.result.content[0].text);
  world.waitText = waitResp.result.content[0].text;
  const statusResp = await callBriefMCP(world, 'relajo_status', { id: world.jobId });
  assert.ok(!statusResp.result.isError, statusResp.result.content[0].text);
  world.statusText = statusResp.result.content[0].text;
});

Then('the worker received the exact brief_file contents', function () {
  const world = this.fileBackedBriefs;
  assert.ok(world.waitText.includes('status=finished'), world.waitText);
  const record = JSON.parse(fs.readFileSync(world.recordPath, 'utf8'));
  assert.strictEqual(record.prompt, world.briefContent);
});

Then('the worker process saw STUDIO_TOKEN and WORKER_MODE with their configured values', function () {
  const world = this.fileBackedBriefs;
  assert.ok(world.waitText.includes('status=finished'), world.waitText);
  const record = JSON.parse(fs.readFileSync(world.recordPath, 'utf8'));
  assert.strictEqual(record.STUDIO_TOKEN, 'studio-abc-123');
  assert.strictEqual(record.WORKER_MODE, 'long-run');
});

Then('the job finishes with status finished and exit code 0', function () {
  const world = this.fileBackedBriefs;
  assert.ok(world.waitText.includes('status=finished'), world.waitText);
  assert.ok(world.waitText.includes('exit_code=0'), world.waitText);
});

Then('both responses are at most 2500 characters, include exact answer_path and error_path files with full output, and report exit_code=7', function () {
  const world = this.fileBackedBriefs;
  for (const [label, text] of [['wait', world.waitText], ['status', world.statusText]]) {
    assert.ok(text.length <= 2500, `${label} length ${text.length} exceeds 2500: ${text}`);
    assert.ok(text.includes('status=failed'), `${label} missing status=failed: ${text}`);
    assert.ok(text.includes('exit_code=7'), `${label} missing exit_code=7: ${text}`);
    const answerPath = extractField(text, 'answer_path');
    const errorPath = extractField(text, 'error_path');
    assert.ok(answerPath, `${label} missing answer_path: ${text}`);
    assert.ok(errorPath, `${label} missing error_path: ${text}`);
    assert.ok(fs.readFileSync(answerPath, 'utf8').includes('A'.repeat(3200)));
    assert.ok(fs.readFileSync(errorPath, 'utf8').includes('stderr-details-line'));
  }
});
