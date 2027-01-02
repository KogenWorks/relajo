const assert = require('node:assert');
const { execFileSync } = require('node:child_process');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const { Given, When, Then } = require('@cucumber/cucumber');

Given('repair-main-89773d66: workers that ignore the termination signal can be started', { timeout: 110000 }, function () {
  this.dir = fs.mkdtempSync(path.join(os.tmpdir(), 'repair-main-'));
  this.driver = path.join(this.dir, 'driver');
  execFileSync('go', ['build', '-o', this.driver, './features/steps/repair-main-89773d66__driver'], { stdio: 'pipe' });
});

When('repair-main-89773d66: their process groups are stopped', { timeout: 100000 }, function () {
  try {
    this.report = execFileSync(this.driver, { encoding: 'utf8', timeout: 90000 }).trim();
  } finally {
    fs.rmSync(this.dir, { recursive: true, force: true });
  }
});

Then('repair-main-89773d66: the report is {string}', function (want) {
  assert.strictEqual(this.report, want, `driver report: got ${this.report}, want ${want}`);
});
