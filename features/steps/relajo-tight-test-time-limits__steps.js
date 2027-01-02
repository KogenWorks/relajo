const { When, Then, After } = require('@cucumber/cucumber');
const assert = require('node:assert/strict');
const { spawn } = require('node:child_process');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');

const P = 'relajo-tight-test-time-limits:';

const loadedHost = [
  {
    file: 'runner/serve.go',
    find: 'cmd := exec.Command(j.Command[0], j.Command[1:]...)',
    replace: `slowStart := "0.6"
	if strings.Contains(strings.Join(j.Command, " "), "sleep 60 &") {
		slowStart = "7"
	}
	cmd := exec.Command("/bin/sh", append([]string{"-c", "sleep " + slowStart + "; exec \\"$0\\" \\"$@\\""}, j.Command...)...)`,
  },
  {
    file: 'runner/store.go',
    find: 'func (s *Store) FinishJob(ctx context.Context, id string, exitCode int, result string) error {',
    replace: '$&\n\ttime.Sleep(400 * time.Millisecond)',
  },
  {
    file: 'runner/store.go',
    find: 'func (s *Store) RecordJobProcess(ctx context.Context, id string, pid, pgid int, startTime string) error {',
    replace: '$&\n\ttime.Sleep(600 * time.Millisecond)',
  },
  {
    file: 'cmd/rel/main.go',
    find: 'execCmd := exec.CommandContext(harnessCtx, hc.Args[0], hc.Args[1:]...)',
    replace: `for _, argument := range hc.Args {
				if argument == "sleep" {
					time.Sleep(6 * time.Second)
				}
			}
			$&`,
  },
];

const brokenProducts = {
  'jobs lose their env values': [{
    file: 'runner/serve.go',
    find: 'env = withEnvVar(env, k, j.Env[k])',
    replace: 'env = withEnvVar(env, k, "")',
  }],
  'the hang guard overrides a longer timeout': [{
    file: 'runner/supervise.go',
    find: 'hangTimeout = max(hangTimeout, jobTimeout)',
    replace: 'hangTimeout = min(hangTimeout, jobTimeout)',
  }],
  'job timeouts are ignored': [{
    file: 'runner/supervise.go',
    find: 'timeoutCh = timer.C',
    replace: 'timeoutCh = nil',
  }],
  'job output is not captured in the answer file': [{
    file: 'runner/serve.go',
    find: 'stdoutWriter = io.MultiWriter(rateWriter, answerFile)',
    replace: 'stdoutWriter = rateWriter',
  }],
  'a finishing job does not wake the wait': [
    {
      file: 'runner/wait.go',
      find: 'changed := w.Store.JobChanged()',
      replace: 'var changed <-chan struct{}',
    },
    {
      file: 'runner/wait.go',
      find: 'hasWakeFile := w.Store.wakePath() != ""',
      replace: 'hasWakeFile := false',
    },
  ],
  'the MCP wait obeys the tool timeout': [{
    file: 'runner/mcp.go',
    find: 'params.Name == toolWait || params.Name == toolMessage',
    replace: 'params.Name == toolMessage',
  }],
  'stopping a job leaves its processes running': [{
    file: 'runner/proc_kill.go',
    find: 'func KillProcessGroup(pgid int, pid int, expectedStartTime string) (bool, error) {',
    replace: '$&\n\tif pgid > 0 || pid > 0 {\n\t\treturn true, nil\n\t}',
  }],
};

function runTests(world, faults, packages, count) {
  const directory = fs.mkdtempSync(path.join(world.root, 'run-'));
  const sources = new Map();
  for (const fault of faults) {
    const source = path.resolve(fault.file);
    const text = sources.get(source) ?? fs.readFileSync(source, 'utf8');
    assert.ok(text.includes(fault.find), `cannot inject a fault: ${fault.file} no longer has ${fault.find}`);
    sources.set(source, text.replace(fault.find, fault.replace));
  }
  const replaced = {};
  for (const [source, text] of sources) {
    replaced[source] = path.join(directory, path.basename(source));
    fs.writeFileSync(replaced[source], text);
  }
  const overlay = path.join(directory, 'overlay.json');
  fs.writeFileSync(overlay, JSON.stringify({ Replace: replaced }));
  const args = ['test', `-count=${count}`, '-vet=off', ...packages];
  const goFlags = [process.env.GOFLAGS, `-overlay=${overlay}`].filter(Boolean).join(' ');
  return new Promise((resolve, reject) => {
    const child = spawn('go', args, { detached: true, env: { ...process.env, PWD: process.cwd(), GOFLAGS: goFlags } });
    world.children.add(child);
    let output = '';
    child.stdout.on('data', (data) => { output += data; });
    child.stderr.on('data', (data) => { output += data; });
    child.on('error', reject);
    child.on('close', (status) => {
      world.children.delete(child);
      resolve({ status, output, packages });
    });
  });
}

function startWorld(world) {
  world.tightLimits = { root: fs.mkdtempSync(path.join(os.tmpdir(), 'rel-limits-')), children: new Set() };
  return world.tightLimits;
}

function assertTestsRan(label, { output, packages }) {
  for (const name of packages) {
    const result = new RegExp(`^(ok|FAIL)\\s+\\S+/${name.slice(2)}\\s+[\\d.]+s`, 'm');
    assert.match(output, result, `${label}: ${name} did not finish its tests\n${output.slice(-3000)}`);
  }
  assert.ok(!output.includes('panic: test timed out'), `${label}: the tests hung\n${output.slice(-3000)}`);
}

function failedChecks(output, file) {
  const line = new RegExp(`^\\s+${file.replaceAll('.', '\\.')}:\\d+: .*$`, 'gm');
  return output.match(line) ?? [];
}

async function runAgainstBrokenProducts(world, labels, packages) {
  const state = startWorld(world);
  state.results = await Promise.all(labels.map(async (label) => {
    assert.ok(brokenProducts[label], `unknown broken product ${label}`);
    return [label, await runTests(state, brokenProducts[label], packages, 1)];
  }));
}

When(`${P} a developer runs the Go tests {int} times on a host with slow shell startup, slow PID recording and slow SQLite writes`, { timeout: 600000 }, async function (count) {
  const state = startWorld(this);
  state.results = [['loaded host', await runTests(state, loadedHost, ['./runner', './cmd/rel'], count)]];
});

When(`${P} a developer runs the runner tests against each of these broken products:`, { timeout: 600000 }, async function (table) {
  await runAgainstBrokenProducts(this, table.raw().map(([label]) => label), ['./runner']);
});

When(`${P} a developer runs the CLI tests against each of these broken products:`, { timeout: 600000 }, async function (table) {
  await runAgainstBrokenProducts(this, table.raw().map(([label]) => label), ['./cmd/rel']);
});

Then(`${P} no check fails in:`, function (table) {
  for (const [label, result] of this.tightLimits.results) {
    assertTestsRan(label, result);
    const failures = table.raw().flatMap(([file]) => failedChecks(result.output, file));
    assert.deepEqual(failures, [], `${label}: got failed checks, want none\n${failures.join('\n')}`);
  }
});

function assertEveryRunFails(world, file, sayings) {
  for (const [label, result] of world.tightLimits.results) {
    assertTestsRan(label, result);
    const failures = failedChecks(result.output, file);
    assert.ok(failures.length > 0, `${label}: got no failed check in ${file}, want one\n${result.output.slice(-2000)}`);
    for (const saying of sayings) {
      assert.ok(failures.some((line) => line.includes(saying)), `${label}: got ${failures.join('\n')}, want a failed check saying ${saying}`);
    }
  }
}

Then(`${P} every run reports a failed check in {string}`, function (file) {
  assertEveryRunFails(this, file, []);
});

Then(`${P} every run reports a failed check in {string} saying:`, function (file, table) {
  assertEveryRunFails(this, file, table.raw().map(([saying]) => saying));
});

After({ tags: '@relajo-tight-test-time-limits' }, function () {
  if (!this.tightLimits) return;
  for (const child of this.tightLimits.children) process.kill(-child.pid, 'SIGKILL');
  fs.rmSync(this.tightLimits.root, { recursive: true, force: true, maxRetries: 10, retryDelay: 200 });
});
