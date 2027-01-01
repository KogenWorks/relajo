const assert = require('node:assert/strict');
const { execFileSync } = require('node:child_process');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const { Given, Then } = require('@cucumber/cucumber');

const TEST_FILE = path.join('runner', 'mcp_concurrency_test.go');
const CHECK_PKG = './features/steps/repair-main-d09a81c2__check';
const TEST_NAME = 'TestMCPServerToolCallTimeout';

function runCommand(cmd, args, opts = {}) {
  try {
    const out = execFileSync(cmd, args, {
      encoding: 'utf8',
      stdio: ['ignore', 'pipe', 'pipe'],
      ...opts,
    });
    return { status: 0, output: out };
  } catch (err) {
    const stdout = err.stdout ? String(err.stdout) : '';
    const stderr = err.stderr ? String(err.stderr) : '';
    return {
      status: typeof err.status === 'number' ? err.status : 1,
      output: stdout + stderr,
    };
  }
}

Given('repair-main-d09a81c2: the MCP concurrency test file exists', function () {
  assert.ok(fs.existsSync(TEST_FILE), `expected ${TEST_FILE} to exist`);
});

Then('repair-main-d09a81c2: TestMCPServerToolCallTimeout uses a ToolTimeout greater than 120ms and less than 5s', { timeout: 60 * 1000 }, function () {
  const tmpDir = fs.mkdtempSync(path.join(os.tmpdir(), 'relajo-repair-check-'));
  try {
    const binPath = path.join(tmpDir, 'check');
    const buildRes = runCommand('go', ['build', '-o', binPath, CHECK_PKG]);
    assert.equal(
      buildRes.status,
      0,
      `go build -o ${binPath} ${CHECK_PKG} failed (exit ${buildRes.status}):\n${buildRes.output}`,
    );
    const checkRes = runCommand(binPath, [TEST_FILE]);
    assert.equal(
      checkRes.status,
      0,
      `${CHECK_PKG} ${TEST_FILE} failed (exit ${checkRes.status}):\n${checkRes.output}`,
    );
  } finally {
    fs.rmSync(tmpDir, { recursive: true, force: true });
  }
});

Then('repair-main-d09a81c2: TestMCPServerToolCallTimeout passes under go test -race', { timeout: 60 * 1000 }, function () {
  const args = ['test', '-race', '-count=1', '-v', '-run', `^${TEST_NAME}$`, './runner'];
  const res = runCommand('go', args, {
    env: { ...process.env, CGO_ENABLED: '1' },
  });
  assert.equal(
    res.status,
    0,
    `CGO_ENABLED=1 go ${args.join(' ')} failed (exit ${res.status}) for ${TEST_NAME} in ./runner:\n${res.output}`,
  );
  assert.ok(
    !res.output.includes('[no tests to run]'),
    `CGO_ENABLED=1 go ${args.join(' ')} ran zero tests for ${TEST_NAME} in ./runner:\n${res.output}`,
  );
  assert.ok(
    !res.output.includes(`--- SKIP: ${TEST_NAME}`),
    `CGO_ENABLED=1 go ${args.join(' ')} skipped ${TEST_NAME} in ./runner:\n${res.output}`,
  );
  assert.ok(
    res.output.includes(`--- PASS: ${TEST_NAME}`),
    `CGO_ENABLED=1 go ${args.join(' ')} did not report --- PASS: ${TEST_NAME} in ./runner:\n${res.output}`,
  );
});
