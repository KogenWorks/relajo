const { Given, When, Then, After } = require('@cucumber/cucumber');
const assert = require('assert');
const fs = require('fs');
const os = require('os');
const path = require('path');
const { spawn } = require('child_process');

const packages = ['./cmd/rel', './runner'];
const testsBeforeTheChange = new Set(`
TestBoundJobResultTruncationAndFullFlag TestBoundSessionsLimitValidation
TestCLICamelCaseHooksWithNothingPending TestCLIGlobalAgyInstallWritesNamedFlatHooks
TestCommitmentCLIExtractListCloseAndRemind TestVersionFlagMatchesSubcommand TestJobWaitExitCodes
TestJSONFlagsOutputValidJSON TestFleetHostAndCapabilityReadsUseCacheByDefault
TestCLIHandoffContinuationAndOwnerInbox TestCLIInitAndHostProbeAndScopedCapabilities
TestHostAndCapabilityListsDoNotReadSessions TestJobListReturnsNewestJobsFirst TestCLIHookInstallAndPreToolUse
TestCLIPostToolUseSpool TestCLIPromisesAndChecks TestCLISessionBaseAndFork TestRun TestVersionOutput
TestCLISessionResumeAndStartRefusals TestCLIAutoListAndGaveUpEndedAndStop
TestCLIMessageDeliveryClaudeAndAgyAndReply TestCLIMessageWakeAndExpiredFreshStart
TestMeterListKeepsLastKnownValueAfterFailedRefresh TestMeterListAndJobListAccountReasons
TestSessionsOpenModeDefaultsToOrchestrator TestSessionsStartWithoutPromptPointsToOpen
TestRootHelpQuickstartShowsSessionsOpen TestRemoteDispatchListAttachStopAndRefusal
TestRemoteHostMaxOneAcrossTwoMachines TestRemoteHostWaitAndListSync TestSessionResumePrintTargetsOwningHost
TestCLIReviewPrintIsBlindAndIncludesPromisesAndArtifacts TestCLIReviewRefusesSameFamily
TestCLIReviewRefusesMissingPrerequisites TestCLIReviewStartsReviewerInDirectoryWithOnlyArtifacts
TestSessionsCLIScanFindListRetryAndShow TestSessionsFindDefaultsToBoundedOutputAndSupportsLimitAndFull
TestSessionsFindShortSnippetNotTruncated TestStatsCLIHumanAndJSONLAndPrune TestGuardOverrideCLI
TestTerminalTitle TestWriteTerminalTitleSkipsNonTerminal TestSpawnBriefFileAndValidation
TestRunJobEnvTimeoutAndOutputFiles TestFleetSnapshotBoundAndFull TestFleetInspectRemotePassesFullFlag
TestFleetSnapshotCachedVsRefresh TestScoreHostCandidate TestFindEligibleHostsForCapability
TestHostSnapshotLoadMetricsRoundTrip TestRouteSelectsHealthierHostFromFreshCacheWithoutSSHProbes
TestRouteProbesStaleSnapshotsAndCachesResult TestRouteSingleEligibleHostSkipsProbe
TestRoutePrefersReachableOverUnreachableHost TestHostProberFiltersHealthyAndOverwritesSnapshot
TestHostScopedCapabilitiesDoNotCollide TestLegacyCapabilitiesMigrationAddsHostColumn
TestDispatchHeadroomChecksAndRefusalOnlyRecording TestDefaultConfigContentHasNoOwnerSpecificCapabilities
TestHostScopedCapabilityClaimRespectsHostLimit TestSaveHostProbeKeepsCustomLimitsAndAppliesDeclaredOnes
TestDispatchRecordsHeadroomWaitOnlyWhenViolatedFloorChanges TestMCPFleetProbesHostsOnlyOnRefresh
TestStatusPollsRemoteHostOnlyWhenTargeted TestMCPToolsListIncludesExampleAndAvoidHints
TestExtractStreamJSONAnswer TestFormatJobResultExtractsStreamJSONAndWritesRawFile
TestHarnessFinalAnswerReadsAgyNestedResponse TestRetryJob TestSessionFamily
TestSaveAndListJobArtifactsSnapshot TestSaveJobArtifactRefusesSymlink TestCheckReviewFamily
TestPrepareReviewDirHoldsOnlyArtifacts TestBuildReviewPromptContainsOnlyRubricPromisesArtifacts
TestBlindReviewEnvironStripsRelajoIdentity TestServerConcurrentJobCompletionsPersistAllResults
TestStoreFinishJobRetriesAfterExternalLock TestServerStaysAliveOnTransientSQLiteBusy
TestSessionsListUsesIndexesAndPreservesOrder TestSessionsToolContactsHostsOnlyOnRefresh
TestOpenStoreMigratesOnlyOutdatedSchema TestConfigCacheTTLsAndSummarizer
TestDeriveCacheStatePerProviderAndSwitches TestIncrementalRollingSummaryAfterTranscriptDeletion
TestEvaluateOutcomeAndTrivialSkipsModel TestSearchSessionsFTSPunctuationIdentifiers
TestChildSummaryDigestAndParentDelivery TestDecideRetrySmartRetry
TestCrossHostCatalogSyncNoTranscriptsOrSecrets TestScanAndIndexSessions TestHooksRecordZeroTokenRuntimeStates
TestScanIndexesEachAntigravityCLIConversationOnce TestSearchSessionsMatchesPointerValues
TestExtractCommitmentsAskConstraintReversal TestCloseCommitmentRequiresValidProof
TestUntrustedToolOutputNeverPromoted TestPostCompactionAndPreTurnInjectionBoundedAndFramed
TestTokenUsageNullablePersistence TestParseHarnessUsageLine TestPreToolGuardrailsAndOverrides
TestPostToolUseSpoolAndPreCompactLogEvents TestEventRetentionPrunePreservesNewEventsAndSessions
TestConfigEventRetentionDaysDefaultAndCustom TestSendPeerMessageLocalAndRemoteWithAttachment
TestDuplicatePeerMessagesGetDistinctIDs TestContinuationLineageRouting TestSelectAndExecuteSafeWakeTransport
TestTrackedHandoffAndOwnerInbox TestInstallClaudeHooksPreservesExistingAndDeduplicates TestHandlePreToolUse
TestHandlePostToolUseSpooling TestConfigSpoolBytes TestBuildStartCommandSetsWorkerRole
TestParseTranscriptHasSuccessfulFileRead TestBuildForkCommand TestHandlePreCompactAndStop
TestSendPeerMessageResolvesHostAliasByRemoteHostname TestHandlePreToolUseByLaunchMode TestSelectLaunch
TestMCPCallerIdentifiedFromHarnessSignalOnEveryCall TestMCPCallerFollowsReplacedClaudeConversation
TestMCPCallerBrokenClaudeRecordFailsTheCall TestMCPCallerIsNotifiedByNotifyMe
TestMCPCallerChosenSessionOverride TestMCPServerConcurrentToolCalls TestMCPServerToolCallTimeout
TestMCPServerSerializesConcurrentResponses TestMCPMessageToolOffersWakeAndNotifyMe
TestMCPMessageWakeAndNotifyMe TestMCPConfigReloadOnMtimeChange TestMCPStaleBinaryWarning
TestMCPConfigReloadInvalidConfigReturnsErrorAndRecovers TestMCPConfigReloadConcurrentRaceFree
TestMCPServerWaitExceedsDefaultToolTimeout TestMCPServerWaitValidationAndOtherToolsStillTimeout
TestInstallClaudeAndAgyHooksForMessages TestMessageStoreAndResolveTarget
TestWakeSessionForMessageWarmAndExpired TestServerCheckRunningWorkersNotifiesParentOnce
TestServerCheckRunningWorkersInspectsOnlyActiveChildren TestConfigAccountsPreferAndMinRemaining
TestConfigRejectsMultipleAgyAccounts TestConfigExplicitZeroMinRemaining TestParseAgyUsage
TestReadCodexUsageNewest TestParseClaudeRateLimitEvent TestSelectAccount
TestBuildStartCommandClaudeStreamJSON TestServerTickSelectsAccountAndPollsUsage TestConfigAccountDisabled
TestSelectAccountTaperedReserve TestSelectAccountFiltersInvalidMeters TestSessionRole
TestConfigParseHostsAndFindFirstByName TestParseJobListMessageAndJSONL TestAttachmentsTarRoundTrip
TestRemoteJobDispatchViaMCP TestRemoteJobPollThrottlingAndWakeOnce TestLocalJobAttachmentsEnv
TestEnsureJobColumnsMigration TestJobWaitSyncsRemoteCompletion
TestSyncRemoteJobsHandlesUnconfiguredAndSSHErrors TestStoreHasSevenTablesAndWAL
TestMaxConcurrencyOneAcrossClaim TestJobExitCodeAndStopProcessGroup TestLeaseExpiryAndStartTimeProtection
TestParseTranscriptHarnessesAndStuckPatterns TestResumeCommandModelSelection TestResumeAndStartCommands
TestConfigRefusesBadTierEffort TestMCPRelajoSpawn TestWakeOnJobEndAndWaitingPingsAndCacheExpiry
TestHasSuccessfulToolResultByHarness TestServiceActivation
TestPlannedHarnessChangesPreserveUnrelatedContentAndSettle TestSQLiteDriver
TestReapDeadLocalJobsIgnoresTheLease TestPollUsageBacksOffWhileNetworkIsUnreachable
TestRefreshUsageGivesAgyProbeTimeoutAboveTenSeconds TestExecAgyUsageRunnerKillsHungProcessOnContextDeadline
TestJobWaitWakesPromptlyOnFinish TestJobWaitWakesPromptlyAcrossStores TestJobWaitDoesNotReapOrPollRemoteHosts
`.split(/\s+/).filter(Boolean));

const pad = (bytes) => (found) => `${found}${'x'.repeat(bytes)}`;
const noStatement = () => 'SELECT 1';

const regressions = {
  'an allowed hook call returns output': {
    find: /func HandlePreToolUseWithStore\(/g,
    replace: () => `func HandlePreToolUseWithStore(ctx context.Context, store *Store, in HookInput, role, namespace string) ([]byte, error) {
out, err := unchangedPreToolUse(ctx, store, in, role, namespace)
if err == nil && len(out) == 0 {
out = []byte(" ")
}
return out, err
}

func unchangedPreToolUse(`,
  },
  'the session list grows': { find: /harness=%s namespace=%s host=%s state=%s/g, replace: pad(2000) },
  'the job list grows': { find: /status=%s capability=%s namespace=%s/g, replace: pad(2000) },
  'the MCP instructions grow': { find: /Delegate bounded, self-contained/g, replace: pad(1200) },
  'the MCP tool schemas grow': { find: /Avoid: needless refresh\./g, replace: pad(4000) },
  'the MCP session list grows': { find: /cwd=%s%s prompt=%q/g, replace: pad(2000) },
  'pending messages lose their index': {
    find: /CREATE INDEX IF NOT EXISTS \w+ ON messages\s*\(\s*session_id[^)]*\)/g,
    replace: noStatement,
  },
  'the job of a session loses its index': {
    find: /CREATE INDEX IF NOT EXISTS \w+ ON jobs\s*\(\s*session_id[^)]*\)/g,
    replace: noStatement,
  },
  'queued jobs lose their index': {
    find: /CREATE INDEX IF NOT EXISTS \w+ ON jobs\s*\(\s*status[^)]*\)/g,
    replace: noStatement,
  },
};

function go(world, args) {
  return new Promise((resolve, reject) => {
    const child = spawn('go', args, { detached: true, env: { ...process.env, PWD: process.cwd() } });
    world.budgetRuns.add(child);
    let output = '';
    child.stdout.on('data', (data) => { output += data; });
    child.stderr.on('data', (data) => { output += data; });
    child.on('error', reject);
    child.on('close', (status) => {
      world.budgetRuns.delete(child);
      resolve({ status, output });
    });
  });
}

async function addedTests(world) {
  const listed = await Promise.all(packages.map(async (name) => {
    const { status, output } = await go(world, ['test', '-vet=off', '-list', '.', name]);
    assert.strictEqual(status, 0, `go test -list ${name}: got exit ${status}, want 0\n${output}`);
    const tests = output.split('\n').filter((line) => /^(Test|Fuzz|Example)/.test(line) && !testsBeforeTheChange.has(line));
    return { name, tests };
  }));
  return listed.filter(({ tests }) => tests.length > 0);
}

function overlay(world, label) {
  const regression = regressions[label];
  assert.ok(regression, `got unknown regression ${label}, want a known one`);
  const directory = fs.mkdtempSync(path.join(world.budgetDir, 'regression-'));
  const replaced = {};
  for (const name of packages) {
    for (const file of fs.readdirSync(name).filter((entry) => entry.endsWith('.go') && !entry.endsWith('_test.go'))) {
      const source = path.resolve(name, file);
      const text = fs.readFileSync(source, 'utf8');
      const changed = text.replace(regression.find, regression.replace);
      if (changed === text) continue;
      const target = path.join(directory, `${Object.keys(replaced).length}-${file}`);
      fs.writeFileSync(target, changed);
      replaced[source] = target;
    }
  }
  if (Object.keys(replaced).length === 0) return null;
  const map = path.join(directory, 'overlay.json');
  fs.writeFileSync(map, JSON.stringify({ Replace: replaced }));
  return map;
}

async function runAdded(world, added, flags) {
  const runs = await Promise.all(added.map(({ name, tests }) => go(world,
    ['test', '-count=1', '-vet=off', ...flags, '-run', `^(${tests.join('|')})$`, name])));
  return {
    status: runs.find((run) => run.status !== 0)?.status ?? 0,
    output: runs.map((run) => run.output).join(''),
  };
}

Given('ci-enforce-token-and-query-budgets: the tests that existed before this change', function () {
  this.budgetRuns = new Set();
  this.budgetDir = fs.mkdtempSync(path.join(os.tmpdir(), 'rel-budget-'));
});

When('ci-enforce-token-and-query-budgets: the added tests run with each of these regressions:', { timeout: 110000 }, async function (table) {
  const labels = table.raw().map(([label]) => label);
  const maps = labels.map((label) => overlay(this, label));
  this.budgetAdded = await addedTests(this);
  this.budgetResults = [];
  if (this.budgetAdded.length === 0) return;
  this.budgetUnchanged = await runAdded(this, this.budgetAdded, []);
  const pending = labels.map((label, index) => ({ label, map: maps[index] }));
  const worker = async () => {
    for (let next = pending.shift(); next; next = pending.shift()) {
      const result = next.map
        ? await runAdded(this, this.budgetAdded, ['-overlay', next.map])
        : { status: 0, output: 'found no source to change' };
      this.budgetResults.push({ label: next.label, ...result });
    }
  };
  await Promise.all([worker(), worker(), worker(), worker()]);
});

Then('ci-enforce-token-and-query-budgets: the added tests pass unchanged and fail for every regression', function () {
  assert.ok(this.budgetAdded.length > 0, 'got no added test in cmd/rel or runner, want budget tests');
  assert.strictEqual(this.budgetUnchanged.status, 0, `unchanged code: got a failure, want a pass\n${this.budgetUnchanged.output.slice(-3000)}`);
  const missed = this.budgetResults.filter(({ status, output }) => status === 0 || !output.includes('--- FAIL'));
  const report = missed.map(({ label, status, output }) => `${label}: got exit ${status}, want a failing test\n${output.slice(-1500)}`);
  assert.strictEqual(missed.length, 0, report.join('\n'));
});

After({ tags: '@ci-enforce-token-and-query-budgets' }, function () {
  for (const child of this.budgetRuns) process.kill(-child.pid, 'SIGKILL');
  fs.rmSync(this.budgetDir, { recursive: true, force: true, maxRetries: 10, retryDelay: 200 });
});
