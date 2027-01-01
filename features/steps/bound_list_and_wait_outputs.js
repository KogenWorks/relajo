const { Given, When, Then, After, BeforeAll, AfterAll } = require('@cucumber/cucumber');
const assert = require('assert');
const fs = require('fs');
const os = require('os');
const path = require('path');
const { spawn, spawnSync } = require('child_process');

let boundBuildDir;
let boundRelBinary;

BeforeAll({ timeout: 600000 }, function () {
  boundBuildDir = fs.mkdtempSync(path.join(os.tmpdir(), 'rel-bound-bin-'));
  boundRelBinary = path.join(boundBuildDir, 'rel');
  const built = spawnSync('go', ['build', '-o', boundRelBinary, './cmd/rel'], { encoding: 'utf8' });
  assert.strictEqual(built.status, 0, built.stderr);
});

AfterAll(function () {
  if (boundBuildDir) fs.rmSync(boundBuildDir, { recursive: true, force: true });
});

After(function () {
  const world = this.boundListWait;
  if (!world) return;
  for (const child of world.children) {
    if (child.exitCode === null) {
      child.kill('SIGKILL');
    }
  }
  fs.rmSync(world.root, { recursive: true, force: true, maxRetries: 10, retryDelay: 200 });
});

function initBoundWorld(ctx) {
  if (ctx.boundListWait) return ctx.boundListWait;
  const root = fs.mkdtempSync(path.join(os.tmpdir(), 'rel-bound-'));
  const work = path.join(root, 'work');
  const home = path.join(root, 'home');
  const dbPath = path.join(root, 'rel.db');
  const configPath = path.join(root, 'config.toml');
  fs.mkdirSync(work, { recursive: true });
  fs.mkdirSync(home, { recursive: true });
  fs.writeFileSync(configPath, [
    '[capabilities]',
    'default = 2',
    '',
    '[tiers.cheap]',
    'harness = "claude"',
    'model = "haiku"',
    'capability = "default"',
    '',
  ].join('\n'));
  const env = {
    ...process.env,
    HOME: home,
    RELAJO_DB: dbPath,
    RELAJO_CONFIG: configPath,
  };
  ctx.boundListWait = {
    root,
    work,
    home,
    dbPath,
    configPath,
    env,
    children: [],
    lastOutput: '',
    jobId: '',
    fullResult: '',
  };
  return ctx.boundListWait;
}

function runBoundRel(args, world) {
  const res = spawnSync(boundRelBinary, ['--db', world.dbPath, ...args], {
    cwd: world.work,
    env: world.env,
    encoding: 'utf8',
    timeout: 30000,
  });
  assert.strictEqual(res.status, 0, `${res.stdout}${res.stderr}`);
  return res.stdout;
}

function boundSqlExec(dbPath, sql, params = []) {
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

function callBoundMCPStatus(world, args) {
  return new Promise((resolve, reject) => {
    const child = spawn(boundRelBinary, ['--db', world.dbPath, 'mcp'], {
      cwd: world.work,
      env: world.env,
      stdio: ['pipe', 'pipe', 'pipe'],
    });
    world.children.push(child);
    let buffer = '';
    const messages = [];
    const timer = setTimeout(() => {
      child.kill('SIGKILL');
      reject(new Error('MCP call timed out'));
    }, 15000);
    child.stdout.on('data', (chunk) => {
      buffer += chunk.toString('utf8');
      let idx;
      while ((idx = buffer.indexOf('\n')) >= 0) {
        const line = buffer.slice(0, idx).trim();
        buffer = buffer.slice(idx + 1);
        if (!line) continue;
        const msg = JSON.parse(line);
        messages.push(msg);
        if (msg.id === 2) {
          clearTimeout(timer);
          child.kill('SIGKILL');
          if (msg.error) {
            reject(new Error(JSON.stringify(msg.error)));
            return;
          }
          resolve(msg.result.content.map((c) => c.text).join('\n'));
        }
      }
    });
    child.on('error', (err) => {
      clearTimeout(timer);
      reject(err);
    });
    const initReq = {
      jsonrpc: '2.0',
      id: 1,
      method: 'initialize',
      params: { protocolVersion: '2024-11-05', capabilities: {}, clientInfo: { name: 'cucumber', version: '1.0' } },
    };
    const callReq = {
      jsonrpc: '2.0',
      id: 2,
      method: 'tools/call',
      params: { name: 'relajo_status', arguments: args },
    };
    child.stdin.write(JSON.stringify(initReq) + '\n');
    child.stdin.write(JSON.stringify(callReq) + '\n');
  });
}

function noteRowCount(output) {
  return output.split('\n').filter((line) => line.includes(':0:0: note: ')).length;
}

function extractResultPath(output) {
  const match = output.match(/result_path=([^\s]+)/);
  return match ? match[1] : '';
}

Given('a relajo workspace with {int} indexed sessions matching {string}', function (count, query) {
  const world = initBoundWorld(this);
  const claudeDir = path.join(world.home, '.claude', 'projects', 'repo');
  fs.mkdirSync(claudeDir, { recursive: true });
  for (let i = 1; i <= count; i++) {
    const id = `bound-sess-${String(i).padStart(2, '0')}`;
    const transcript = path.join(claudeDir, `${id}.jsonl`);
    const lines = [
      JSON.stringify({ type: 'user', timestamp: '2026-01-01T00:00:00Z', message: { content: `Work on ${query} task ${i}` } }),
      JSON.stringify({ type: 'assistant', timestamp: '2026-01-01T00:00:05Z', message: { content: [{ type: 'text', text: `Done ${query} task ${i}` }] } }),
    ].join('\n') + '\n';
    fs.writeFileSync(transcript, lines);
  }
  runBoundRel(['sessions', 'scan', '--home', world.home], world);
});

Given('a relajo workspace with a finished job whose result is {int} characters long', function (length) {
  const world = initBoundWorld(this);
  runBoundRel(['capability', 'add', 'default', '--max', '2'], world);
  const jobId = runBoundRel(['job', 'add', '--capability', 'default', '--cwd', world.work, '--', 'true'], world).trim();
  const fullResult = ('ALPHA-BEGIN-' + 'x'.repeat(length) + '-OMEGA-END').slice(0, length);
  assert.strictEqual(fullResult.length, length);
  boundSqlExec(
    world.dbPath,
    'UPDATE jobs SET status = ?, exit_code = ?, result = ?, finished_at = ? WHERE id = ?',
    ['finished', 0, fullResult, 1767225600, jobId],
  );
  world.jobId = jobId;
  world.fullResult = fullResult;
});

When('I run {string} without a limit', function (cmdText) {
  const world = this.boundListWait;
  world.lastOutput = runBoundRel(cmdText.split(' ').slice(1), world);
});

When('I run {string} without full', function (cmdText) {
  const world = this.boundListWait;
  world.lastOutput = runBoundRel(cmdText.split(' ').slice(1), world);
});

When('I run {string}', function (cmdText) {
  const world = this.boundListWait;
  world.lastOutput = runBoundRel(cmdText.split(' ').slice(1), world);
});

When('I run {string} on that job without full', function (cmdText) {
  const world = this.boundListWait;
  world.lastOutput = runBoundRel([...cmdText.split(' ').slice(1), world.jobId, '--timeout', '5s'], world);
});

When('I run {string} on that job with full', function (cmdText) {
  const world = this.boundListWait;
  world.lastOutput = runBoundRel([...cmdText.split(' ').slice(1), world.jobId, '--timeout', '5s', '--full'], world);
});

When('I call MCP tool relajo_status on that job without full', async function () {
  const world = this.boundListWait;
  world.lastOutput = await callBoundMCPStatus(world, { id: world.jobId });
});

Then('the output contains {int} session rows and indicates more of {int} sessions exist', function (shown, total) {
  const world = this.boundListWait;
  assert.strictEqual(noteRowCount(world.lastOutput), shown, world.lastOutput);
  assert.ok(world.lastOutput.includes(`showing ${shown} of ${total} sessions`), world.lastOutput);
});

Then('the output contains {int} session rows without a truncation warning', function (shown) {
  const world = this.boundListWait;
  assert.strictEqual(noteRowCount(world.lastOutput), shown, world.lastOutput);
  assert.ok(!world.lastOutput.includes('truncated:0:0: warning:'), world.lastOutput);
});

Then('the job list output truncates the inline result and prints a readable path containing the full {int}-character result', function (length) {
  const world = this.boundListWait;
  assert.ok(!world.lastOutput.includes(world.fullResult), 'expected inline result to be truncated');
  assert.ok(world.lastOutput.includes('result_truncated=true'), world.lastOutput);
  assert.ok(world.lastOutput.includes(`result_bytes=${length}`), world.lastOutput);
  const resultPath = extractResultPath(world.lastOutput);
  assert.ok(resultPath, `missing result_path in: ${world.lastOutput}`);
  assert.strictEqual(fs.readFileSync(resultPath, 'utf8'), world.fullResult);
});

Then('the output contains a bounded summary and a readable path containing the full {int}-character result', function (length) {
  const world = this.boundListWait;
  assert.ok(!world.lastOutput.includes(world.fullResult), 'expected inline result to be truncated');
  assert.ok(world.lastOutput.includes('ALPHA-BEGIN-'), world.lastOutput);
  assert.ok(world.lastOutput.includes('result_truncated=true'), world.lastOutput);
  assert.ok(world.lastOutput.includes(`result_bytes=${length}`), world.lastOutput);
  const resultPath = extractResultPath(world.lastOutput);
  assert.ok(resultPath, `missing result_path in: ${world.lastOutput}`);
  assert.strictEqual(fs.readFileSync(resultPath, 'utf8'), world.fullResult);
});

Then('the output contains the full {int}-character result inline', function (length) {
  const world = this.boundListWait;
  assert.strictEqual(world.fullResult.length, length);
  assert.ok(world.lastOutput.includes(world.fullResult), 'expected full result inline');
  assert.ok(!world.lastOutput.includes('result_truncated=true'), world.lastOutput);
});
