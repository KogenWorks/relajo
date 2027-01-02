package runner

import (
	"bytes"
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"log"
	"maps"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"
)

const (
	DefaultLeaseDuration       = 60 * time.Second
	DefaultPollInterval        = 100 * time.Millisecond
	DefaultRemotePollInterval  = time.Minute
	DefaultWorkerCheckInterval = time.Minute
	DefaultActiveWorkerWindow  = 24 * time.Hour
	firstUsagePollGrace        = 2 * time.Second
	maxUnreachableMeterBackoff = time.Hour
	messageWakeInterval        = 500 * time.Millisecond
	DefaultAliasSyncInterval   = time.Minute
	maxResultBytes             = 4096
	logPreviewRunes            = 200
)

type ResumeRunner interface {
	RunResume(ctx context.Context, hc HarnessCommand) error
}

type ExecResumeRunner struct{}

func (ExecResumeRunner) RunResume(ctx context.Context, hc HarnessCommand) error {
	if len(hc.Args) == 0 {
		return errors.New("empty resume command")
	}
	cmd := exec.CommandContext(ctx, hc.Args[0], hc.Args[1:]...)
	if hc.Dir != "" {
		cmd.Dir = hc.Dir
	}
	if len(hc.Env) > 0 {
		cmd.Env = append(os.Environ(), hc.Env...)
	}
	if err := hc.PrepareLeanAgent(cmd.Environ()); err != nil {
		return err
	}
	return cmd.Run()
}

type Server struct {
	Store               *Store
	Config              Config
	Host                string
	LeaseDuration       time.Duration
	PollInterval        time.Duration
	RemotePollInterval  time.Duration
	WorkerCheckInterval time.Duration
	UsagePollInterval   time.Duration
	AliasSyncInterval   time.Duration
	HangTimeout         time.Duration
	DrainTimeout        time.Duration
	WakeRunner          ResumeRunner
	SSHRunner           SSHRunner
	AgyUsageRunner      AgyUsageRunner
	ResourceReader      ResourceReader
	Logger              *log.Logger
	waitMu              sync.Mutex
	waitCauses          map[string]string
	meterWaits          map[string]string
	firstUsagePoll      <-chan struct{}
	lastRemotePoll      map[string]time.Time
	lastWorkerCheck     time.Time
	lastMessageWake     time.Time
	wakingMu            sync.Mutex
	waking              map[string]bool
	lastIdlePingCheck   time.Time
	lastUsagePoll       time.Time
	lastAliasSync       time.Time
	unreachableMeters   map[string]meterBackoff
}

type meterBackoff struct {
	delay   time.Duration
	retryAt time.Time
}

func (s *Server) leaseDuration() time.Duration {
	if s.LeaseDuration > 0 {
		return s.LeaseDuration
	}
	return DefaultLeaseDuration
}

func (s *Server) pollInterval() time.Duration {
	if s.PollInterval > 0 {
		return s.PollInterval
	}
	return DefaultPollInterval
}

func (s *Server) hangTimeout() time.Duration {
	if s.HangTimeout > 0 {
		return s.HangTimeout
	}
	return DefaultHangTimeout
}

func (s *Server) drainTimeout() time.Duration {
	if s.DrainTimeout > 0 {
		return s.DrainTimeout
	}
	return DefaultDrainTimeout
}

func (s *Server) remotePollInterval() time.Duration {
	if s.RemotePollInterval > 0 {
		return s.RemotePollInterval
	}
	return DefaultRemotePollInterval
}

func (s *Server) workerCheckInterval() time.Duration {
	if s.WorkerCheckInterval > 0 {
		return s.WorkerCheckInterval
	}
	return DefaultWorkerCheckInterval
}

func (s *Server) usagePollInterval() time.Duration {
	if s.UsagePollInterval > 0 {
		return s.UsagePollInterval
	}
	return DefaultUsagePollInterval
}

func (s *Server) aliasSyncInterval() time.Duration {
	if s.AliasSyncInterval > 0 {
		return s.AliasSyncInterval
	}
	return DefaultAliasSyncInterval
}

func (s *Server) agyUsageRunner() AgyUsageRunner {
	if s.AgyUsageRunner != nil {
		return s.AgyUsageRunner
	}
	return ExecAgyUsageRunner{}
}

func (s *Server) resourceReader() ResourceReader {
	if s.ResourceReader != nil {
		return s.ResourceReader
	}
	return DefaultResourceReader{}
}

func (s *Server) localHost() string {
	if s.Host != "" {
		return s.Host
	}
	if h, err := os.Hostname(); err == nil && h != "" {
		return h
	}
	return "localhost"
}

func (s *Server) sshRunner() SSHRunner {
	if s.SSHRunner != nil {
		return s.SSHRunner
	}
	return ExecSSHRunner{}
}

func (s *Server) wakeRunner() ResumeRunner {
	if s.WakeRunner != nil {
		return s.WakeRunner
	}
	return ExecResumeRunner{}
}

func (s *Server) logf(format string, args ...any) {
	if s.Logger != nil {
		s.Logger.Printf(format, args...)
	}
}

func (s *Server) holdQueuedJob(ctx context.Context, job Job, cause, reason string) (reasonChanged bool) {
	s.waitMu.Lock()
	defer s.waitMu.Unlock()
	if job.WaitReason != "" && s.waitCauses[job.ID] == cause {
		return false
	}
	if err := s.Store.SetJobWaitReason(ctx, job.ID, reason); err != nil {
		s.logf("job %s: record wait reason: %v", job.ID, err)
		return false
	}
	if s.waitCauses == nil {
		s.waitCauses = map[string]string{}
	}
	s.waitCauses[job.ID] = cause
	s.logf("job %s waiting: %s", job.ID, reason)
	return job.WaitReason != reason
}

func (s *Server) forgetWaitCause(jobID string) {
	s.waitMu.Lock()
	defer s.waitMu.Unlock()
	delete(s.waitCauses, jobID)
}

func (s *Server) holdForMeter(ctx context.Context, job Job, harness, reason string, now time.Time) {
	newForJob := s.holdQueuedJob(ctx, job, reason, reason)
	state := cmp.Or(job.Tier, harness)
	previous := s.meterWaits[state]
	if s.meterWaits == nil {
		s.meterWaits = map[string]string{}
	}
	s.meterWaits[state] = reason
	if !newForJob || previous == reason {
		return
	}
	_, _ = s.Store.RecordEvent(ctx, Event{
		Namespace: job.Namespace,
		JobID:     job.ID,
		SessionID: job.SessionID,
		Harness:   harness,
		Tier:      job.Tier,
		Kind:      EventMeterWait,
		Reason:    reason,
		CreatedAt: now.Unix(),
	})
}

func (s *Server) awaitingFirstUsagePoll() bool {
	select {
	case <-s.firstUsagePoll:
		return false
	default:
		return s.firstUsagePoll != nil
	}
}

func (s *Server) refuseForHeadroom(ctx context.Context, job Job, host, cause, reason string, now time.Time) {
	if !s.holdQueuedJob(ctx, job, cause, reason) {
		return
	}
	_ = s.Store.RecordDispatchRefusal(ctx, DispatchRefusal{
		Host:       host,
		JobID:      job.ID,
		Capability: job.Capability,
		Reason:     reason,
		CreatedAt:  now.Unix(),
	})
	_, _ = s.Store.RecordEvent(ctx, Event{
		Namespace: job.Namespace,
		JobID:     job.ID,
		SessionID: job.SessionID,
		Tier:      job.Tier,
		Kind:      EventHeadroomRefusal,
		Reason:    reason,
		Detail:    map[string]any{"host": host, "capability": job.Capability},
		CreatedAt: now.Unix(),
	})
}

func (s *Server) Run(ctx context.Context) (err error) {
	if err := s.recoverAtStartup(ctx); err != nil {
		return err
	}
	var wg sync.WaitGroup
	defer wg.Wait()
	ctx, stopJobs := context.WithCancel(ctx)
	defer stopJobs()

	var jobQueued <-chan struct{}
	if listener, listenErr := listenForQueuedJobs(s.Store.Path, s.logf); listenErr != nil {
		s.logf("wake socket unavailable, polling only: %v", listenErr)
	} else {
		defer func() { err = errors.Join(err, listener.close()) }()
		jobQueued = listener.queued
	}

	s.logf("started host=%s poll=%s", s.localHost(), s.pollInterval())

	usagePolled := make(chan struct{})
	releaseMeteredJobs := sync.OnceFunc(func() { close(usagePolled) })
	grace := time.AfterFunc(firstUsagePollGrace, releaseMeteredJobs)
	defer grace.Stop()
	s.firstUsagePoll = usagePolled

	pollCtx, stopPolling := context.WithCancel(ctx)
	var pollers sync.WaitGroup
	defer pollers.Wait()
	defer stopPolling()
	pollFailed := make(chan error, 3)
	pollers.Add(3)
	go func() {
		defer pollers.Done()
		s.pollInBackground(pollCtx, pollFailed, func(ctx context.Context) error {
			defer releaseMeteredJobs()
			return s.PollUsage(ctx)
		})
	}()
	go func() {
		defer pollers.Done()
		s.pollInBackground(pollCtx, pollFailed, s.PollRemoteHosts)
	}()
	go func() {
		defer pollers.Done()
		s.pollInBackground(pollCtx, pollFailed, s.SyncAliases)
	}()

	ticker := time.NewTicker(s.pollInterval())
	defer ticker.Stop()

	scheduleUntilStopped := func() error {
		if err := s.schedule(ctx, &wg); err != nil && ctx.Err() == nil {
			if IsSQLiteBusyError(err) {
				s.logf("scheduler hit transient sqlite lock: %v", err)
				return nil
			}
			return err
		}
		return nil
	}
	if err := scheduleUntilStopped(); err != nil {
		return err
	}
	for {
		select {
		case <-ctx.Done():
			return nil
		case err := <-pollFailed:
			return err
		case <-jobQueued:
			if err := scheduleUntilStopped(); err != nil {
				return err
			}
		case <-ticker.C:
			if err := scheduleUntilStopped(); err != nil {
				return err
			}
		}
	}
}

func (s *Server) pollInBackground(ctx context.Context, failed chan<- error, poll func(context.Context) error) {
	ticker := time.NewTicker(s.pollInterval())
	defer ticker.Stop()
	for {
		if err := poll(ctx); err != nil {
			if ctx.Err() != nil {
				return
			}
			if IsSQLiteBusyError(err) {
				s.logf("background poll hit transient sqlite lock: %v", err)
			} else {
				failed <- err
				return
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (s *Server) Tick(ctx context.Context, wg *sync.WaitGroup) error {
	if err := s.PollUsage(ctx); err != nil {
		return err
	}
	if err := s.PollRemoteHosts(ctx); err != nil {
		return err
	}
	if err := s.SyncAliases(ctx); err != nil {
		return err
	}
	return s.schedule(ctx, wg)
}

func (s *Server) SyncAliases(ctx context.Context) error {
	now := s.Store.nowTime()
	if now.Sub(s.lastAliasSync) < s.aliasSyncInterval() {
		return nil
	}
	s.lastAliasSync = now
	return s.Store.RefreshAliases(ctx)
}

func (s *Server) schedule(ctx context.Context, wg *sync.WaitGroup) error {
	if _, err := s.Store.ReapExpiredLeases(ctx); err != nil {
		return err
	}
	if err := s.dispatchQueuedJobs(ctx, wg, ""); err != nil {
		return err
	}
	if err := s.processWakes(ctx, wg); err != nil {
		return err
	}
	if now := s.Store.nowTime(); now.Sub(s.lastMessageWake) >= messageWakeInterval {
		s.lastMessageWake = now
		if err := s.ProcessMessageWakes(ctx, wg); err != nil {
			return err
		}
	}
	if err := s.processIdlePings(ctx, wg); err != nil {
		return err
	}
	return s.CheckRunningWorkers(ctx)
}

func (s *Server) dispatchQueuedJobs(ctx context.Context, wg *sync.WaitGroup, onlyJobID string) error {
	queued, err := s.Store.ListQueuedLocalJobs(ctx)
	if err != nil {
		return err
	}
	if onlyJobID != "" {
		queued = slices.DeleteFunc(queued, func(j Job) bool { return j.ID != onlyJobID })
	}
	if len(queued) > 0 {
		readings, err := s.Store.ListUsageReadings(ctx)
		if err != nil {
			return err
		}
		now := s.Store.nowTime()
		hostName := s.localHost()
		var hostSnap *HostSnapshot
		if HasHeadroomFloors(s.Config) {
			if snap, snapErr := s.Store.GetHostSnapshot(ctx, hostName); snapErr == nil {
				hostSnap = &snap
			}
		}
		for _, candidate := range queued {
			if s.awaitingFirstUsagePoll() && needsAccount(candidate, s.Config) {
				continue
			}
			var pooled *poolDispatch
			if tier, ok := s.Config.Tiers[candidate.Tier]; ok && tier.IsPool() {
				if harness, _ := JobHarnessAndModel(candidate, s.Config); harness == "" {
					dispatch, err := s.routePoolJob(ctx, candidate, tier, hostName, readings, now)
					if err != nil {
						return err
					}
					if !dispatch.Decision.Selected {
						s.holdForPool(ctx, candidate, dispatch.poolChoice, now)
						continue
					}
					pooled, candidate = &dispatch, dispatch.job
				}
			}
			if HasHeadroomFloors(s.Config) && IsHeavyCapability(candidate.Capability, hostSnap) {
				res, resErr := s.resourceReader().ReadResources(ctx, candidate.Cwd)
				if resErr != nil {
					reason := fmt.Sprintf("unable to read live host resources: %v", resErr)
					s.refuseForHeadroom(ctx, candidate, hostName, reason, reason, now)
					continue
				}
				dec := CheckHostHeadroom(s.Config, res, true)
				if !dec.Allowed {
					s.refuseForHeadroom(ctx, candidate, hostName, dec.Floor, dec.Reason, now)
					continue
				}
			}
			harness, model := JobHarnessAndModel(candidate, s.Config)
			account, selectionReason := "", ""
			if pooled != nil {
				account, selectionReason = pooled.Decision.Account.Name, pooled.Decision.Reason
			} else if harness != "" {
				dec := SelectAccount(s.Config, harness, model, readings, now)
				if !dec.Selected {
					s.holdForMeter(ctx, candidate, harness, dec.WaitReason, now)
					continue
				}
				account, selectionReason = dec.Account.Name, dec.Reason
			}
			var job *Job
			if pooled != nil {
				job, err = s.Store.claimRoutedJob(ctx, candidate, hostName, s.leaseDuration(), account)
			} else {
				job, err = s.Store.ClaimJobForHost(ctx, candidate.ID, hostName, s.leaseDuration(), account)
			}
			if err != nil {
				return err
			}
			if job == nil {
				reason, err := s.Store.claimBlocker(ctx, hostName, candidate)
				if err != nil {
					return err
				}
				if reason != "" {
					s.holdQueuedJob(ctx, candidate, reason, reason)
				}
				continue
			}
			s.forgetWaitCause(job.ID)
			delete(s.meterWaits, cmp.Or(job.Tier, harness))
			selection := ""
			if selectionReason != "" {
				selection = fmt.Sprintf(" account=%s reason=%q", job.Account, selectionReason)
			}
			if pooled != nil {
				selection = fmt.Sprintf(" candidate=%s%s", pooled.Candidate.label(), selection)
			}
			s.logf("job %s dispatched capability=%s tier=%s%s", job.ID, job.Capability, job.Tier, selection)
			if wg != nil {
				wg.Add(1)
				go func(j Job) {
					defer wg.Done()
					s.runJob(ctx, j)
				}(*job)
			} else {
				s.runJob(ctx, *job)
			}
		}
	}
	return nil
}

func needsAccount(job Job, cfg Config) bool {
	if harness, _ := JobHarnessAndModel(job, cfg); harness != "" {
		return true
	}
	tier, ok := cfg.Tiers[job.Tier]
	return ok && tier.IsPool()
}

func (s *Server) RunQueuedJob(ctx context.Context, dbPath, jobID string, report func(error)) error {
	for {
		if _, err := os.Stat(dbPath); err != nil {
			return err
		}
		job, err := s.Store.GetJob(ctx, jobID)
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("job %s not found", jobID)
		}
		if err == nil && job.Status != JobStatusQueued {
			return nil
		}
		_, reapErr := s.Store.ReapExpiredLeases(ctx)
		if err := errors.Join(err, reapErr, s.PollUsage(ctx), s.dispatchQueuedJobs(ctx, nil, jobID)); err != nil {
			report(err)
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(s.pollInterval()):
		}
	}
}

func (s *Server) PollUsage(ctx context.Context) error {
	now := s.Store.nowTime()
	interval := s.usagePollInterval()
	if !s.lastUsagePoll.IsZero() && now.Sub(s.lastUsagePoll) < interval {
		return nil
	}
	s.lastUsagePoll = now

	cfg := s.Config
	cfg.Accounts = maps.Clone(s.Config.Accounts)
	backingOff := map[string]meterBackoff{}
	for key, account := range cfg.Accounts {
		name := cmp.Or(account.Name, key)
		if backoff, ok := s.unreachableMeters[name]; ok && now.Before(backoff.retryAt) {
			backingOff[name] = backoff
			account.Disabled = true
			cfg.Accounts[key] = account
		}
	}

	for _, failure := range RefreshUsage(ctx, s.Store, cfg, s.agyUsageRunner()) {
		if ctx.Err() != nil {
			break
		}
		if !isNetworkUnreachable(failure.Err) {
			s.logf("account %s: usage poll: %v", failure.Account, failure.Err)
			continue
		}
		delay := min(max(2*s.unreachableMeters[failure.Account].delay, interval), maxUnreachableMeterBackoff)
		backingOff[failure.Account] = meterBackoff{delay: delay, retryAt: now.Add(delay)}
		s.logf("account %s: usage poll: warning: network is unreachable, retrying in %s", failure.Account, delay)
	}
	s.unreachableMeters = backingOff
	return nil
}

func isNetworkUnreachable(err error) bool {
	return strings.Contains(strings.ToLower(err.Error()), "network is unreachable")
}

func withEnvVar(env []string, key, val string) []string {
	prefix := key + "="
	for i, entry := range env {
		if strings.HasPrefix(entry, prefix) {
			env[i] = prefix + val
			return env
		}
	}
	return append(env, prefix+val)
}

func withoutEnvVars(env, keys []string) []string {
	return slices.DeleteFunc(env, func(entry string) bool {
		key, _, _ := strings.Cut(entry, "=")
		return slices.Contains(keys, key)
	})
}

func withEnvEntries(env, entries []string) []string {
	for _, entry := range entries {
		key, val, _ := strings.Cut(entry, "=")
		env = withEnvVar(env, key, val)
	}
	return env
}

func (s *Server) accountForName(name string) (AccountConfig, bool) {
	if name == "" {
		return AccountConfig{}, false
	}
	for _, a := range OrderedAccounts(s.Config, "") {
		if a.Name == name {
			return a, true
		}
	}
	return AccountConfig{}, false
}

func (s *Server) runJob(ctx context.Context, j Job) {
	recordCtx := context.WithoutCancel(ctx)
	if len(j.Command) == 0 {
		writeJobFailureFiles(s.Store.Path, j.ID, "empty command")
		s.finishJob(recordCtx, j.ID, 1, "empty command")
		return
	}
	cmd := exec.Command(j.Command[0], j.Command[1:]...)
	cmd.Dir = j.Cwd
	env := withEnvVar(withoutEnvVars(os.Environ(), harnessSessionEnvKeys()), JobEnvKey, j.ID)
	if j.ParentSessionID != "" {
		env = withEnvVar(env, "RELAJO_SESSION", j.ParentSessionID)
	}
	if j.AttachmentsDir != "" {
		env = withEnvVar(env, "RELAJO_ATTACHMENTS", j.AttachmentsDir)
	}
	if j.Account != "" {
		accountEnv, err := AccountEnv(ctx, s.Config, j.Account)
		if err != nil {
			writeJobFailureFiles(s.Store.Path, j.ID, err.Error())
			s.finishJob(recordCtx, j.ID, 1, err.Error())
			_ = s.ProcessWakes(ctx)
			return
		}
		env = withEnvEntries(env, accountEnv)
		env = withEnvVar(env, "RELAJO_ACCOUNT", j.Account)
		if acct, ok := s.accountForName(j.Account); ok {
			if key, home, ok := accountHomeEnv(acct); ok {
				env = withEnvVar(env, key, home)
			}
		}
	}
	if len(j.Env) > 0 {
		keys := make([]string, 0, len(j.Env))
		for k := range j.Env {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		for _, k := range keys {
			env = withEnvVar(env, k, j.Env[k])
		}
	}
	cmd.Env = env
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	var output cappedBuffer
	output.limit = maxResultBytes
	harness, _ := JobHarnessAndModel(j, s.Config)
	rateWriter := &rateLimitWriter{
		account:   j.Account,
		harness:   harness,
		jobID:     j.ID,
		sessionID: j.SessionID,
		store:     s.Store,
		inner:     &output,
	}
	answerFile, errorFile, filesErr := prepareJobOutputFiles(s.Store.Path, j.ID)
	if filesErr != nil {
		s.logf("job %s: create output files: %v", j.ID, filesErr)
	}
	stdoutWriter := io.Writer(rateWriter)
	stderrWriter := io.Writer(&output)
	if answerFile != nil {
		stdoutWriter = io.MultiWriter(rateWriter, answerFile)
	}
	if errorFile != nil {
		stderrWriter = io.MultiWriter(&output, errorFile)
	}
	closeOutputFiles := func() {
		var closeErr error
		if answerFile != nil {
			closeErr = errors.Join(closeErr, answerFile.Close())
			answerFile = nil
		}
		if errorFile != nil {
			closeErr = errors.Join(closeErr, errorFile.Close())
			errorFile = nil
		}
		if closeErr != nil {
			s.logf("job %s: close output files: %v", j.ID, closeErr)
		}
	}
	defer closeOutputFiles()
	clock := newOutputClock()
	cmd.Stdout = clock.watch(stdoutWriter)
	cmd.Stderr = clock.watch(stderrWriter)

	if err := cmd.Start(); err != nil {
		if errorFile != nil {
			_, _ = io.WriteString(errorFile, err.Error()+"\n")
		}
		closeOutputFiles()
		s.finishJob(recordCtx, j.ID, 127, err.Error())
		return
	}

	pid := cmd.Process.Pid
	pgid := pid
	startTime, _ := ProcessStartTime(pid)
	_ = s.Store.RecordJobProcess(recordCtx, j.ID, pid, pgid, startTime)
	if cur, err := s.Store.GetJob(recordCtx, j.ID); err == nil && cur.Status == JobStatusFailed && cur.Result == "stopped" {
		_, _ = KillProcessGroup(pgid, pid, startTime)
	}

	lease := s.leaseDuration()
	hbInterval := lease / 3
	if hbInterval < 50*time.Millisecond {
		hbInterval = 50 * time.Millisecond
	}
	if hbInterval > 20*time.Second {
		hbInterval = 20 * time.Second
	}

	hbStop := make(chan struct{})
	hbDone := make(chan struct{})
	go func() {
		defer close(hbDone)
		t := time.NewTicker(hbInterval)
		defer t.Stop()
		for {
			select {
			case <-hbStop:
				return
			case <-t.C:
				_ = s.Store.RenewJobLease(recordCtx, j.ID, lease)
			}
		}
	}()

	waited := make(chan error, 1)
	go func() { waited <- cmd.Wait() }()
	exit := s.superviseJob(ctx, pgid, waited, clock, j.Timeout)
	close(hbStop)
	<-hbDone
	closeOutputFiles()

	finalAnswer, reuseLine, sawEvent := "", "", false
	if !exit.abandoned {
		rateWriter.Flush()
		reuseLine = rateWriter.reuseLine
		finalAnswer, sawEvent = strings.TrimSpace(rateWriter.finalAnswer), rateWriter.sawEvent
	}

	exitCode := 0
	var exitErr *exec.ExitError
	switch {
	case exit.abandoned:
		exitCode = forcedStopExitCode
	case errors.As(exit.err, &exitErr):
		exitCode = exitErr.ExitCode()
	case exit.err != nil:
		exitCode = 1
	}
	result := strings.TrimSpace(output.String())
	if finalAnswer != "" {
		if exitCode == 0 {
			result = finalAnswer
		} else {
			result = strings.TrimSpace(finalAnswer + "\n" + result)
		}
	}
	if result == "" && exit.err != nil && exitCode != 0 {
		result = exit.err.Error()
	}
	if result == "" && sawEvent {
		result = "no final answer found in worker output"
	}
	switch {
	case exit.ending == endedByHangGuard:
		exitCode = hangGuardExitCode
		result = strings.TrimSpace(fmt.Sprintf("terminated by the hang guard after %s without output\n%s", s.hangTimeout(), result))
	case exit.ending == endedByTimeout:
		exitCode = timeoutExitCode
		result = strings.TrimSpace(fmt.Sprintf("terminated after timeout %s\n%s", j.Timeout, result))
	case exit.ending == endedByShutdown && exitCode != 0:
		if j.Idempotent {
			s.logf("job %s interrupted by runner shutdown; it will be queued again", j.ID)
			return
		}
		result = strings.TrimSpace("stopped by runner shutdown\n" + result)
	}
	if reuseLine != "" {
		result = strings.TrimSpace(reuseLine + "\n" + result)
	}
	s.finishJob(recordCtx, j.ID, exitCode, result)
	_ = s.ProcessWakes(ctx)
}

func (s *Server) finishJob(ctx context.Context, id string, exitCode int, result string) {
	if err := s.Store.FinishJob(ctx, id, exitCode, result); err != nil {
		s.logf("job %s: record result: %v", id, err)
		return
	}
	job, err := s.Store.GetJob(ctx, id)
	if err != nil {
		s.logf("job %s: read result: %v", id, err)
		return
	}
	s.logJobEnd(job)
}

func (s *Server) logJobEnd(job Job) {
	switch {
	case job.Status == JobStatusFinished:
		s.logf("job %s finished", job.ID)
	case job.Result == "stopped":
		s.logf("job %s stopped", job.ID)
	default:
		s.logf("job %s failed exit=%d: %s", job.ID, job.ExitCode.Int64, singleLinePreview(job.Result, logPreviewRunes))
	}
}

func (s *Server) PollRemoteHosts(ctx context.Context) error {
	pending, err := s.Store.ListUnfinishedRemoteJobs(ctx)
	if err != nil {
		return err
	}
	if len(pending) == 0 {
		return nil
	}
	byHost := map[string][]Job{}
	for _, j := range pending {
		byHost[j.Host] = append(byHost[j.Host], j)
	}
	if s.lastRemotePoll == nil {
		s.lastRemotePoll = map[string]time.Time{}
	}
	now := s.Store.nowTime()
	interval := s.remotePollInterval()
	for hostName, jobs := range byHost {
		if last, ok := s.lastRemotePoll[hostName]; ok && now.Sub(last) < interval {
			continue
		}
		hostCfg, ok := s.Config.Hosts[hostName]
		if !ok || hostCfg.SSH == "" {
			s.holdRemoteJobs(ctx, jobs, fmt.Sprintf("host %q is not configured with ssh", hostName))
			continue
		}
		s.lastRemotePoll[hostName] = now
		states, err := PollRemoteHostJobs(ctx, s.sshRunner(), hostCfg)
		if err != nil {
			s.holdRemoteJobs(ctx, jobs, fmt.Sprintf("host %q is unreachable: %v", hostName, err))
			for _, j := range jobs {
				if _, holdErr := holdUnreachableJob(ctx, s.Store, j, err); holdErr != nil {
					return holdErr
				}
			}
			continue
		}
		for _, j := range jobs {
			st, ok := states[j.ID]
			if !ok {
				continue
			}
			if st.Status != j.Status || (st.SessionID != "" && st.SessionID != j.SessionID) || st.Result != j.Result || st.WaitReason != j.WaitReason || st.HasExit != j.ExitCode.Valid || (st.HasExit && int64(st.ExitCode) != j.ExitCode.Int64) {
				s.updateRemoteJob(ctx, j, st)
			}
		}
	}
	return nil
}

func (s *Server) holdRemoteJobs(ctx context.Context, jobs []Job, reason string) {
	for _, job := range jobs {
		if job.Status == JobStatusQueued {
			s.holdQueuedJob(ctx, job, reason, reason)
		}
	}
}

func (s *Server) updateRemoteJob(ctx context.Context, job Job, state RemoteJobState) {
	if err := s.Store.UpdateRemoteJob(ctx, job.ID, state); err != nil {
		s.logf("job %s: record remote state: %v", job.ID, err)
		return
	}
	if state.Status == JobStatusQueued && state.WaitReason != "" {
		s.holdQueuedJob(ctx, job, state.WaitReason, state.WaitReason)
	}
	if state.Status == JobStatusFinished || state.Status == JobStatusFailed {
		job.Status, job.Result = state.Status, state.Result
		job.ExitCode = sql.NullInt64{Int64: int64(state.ExitCode), Valid: state.HasExit}
		s.logJobEnd(job)
	}
}

func runDetachedWhenTracked(wg *sync.WaitGroup, run func()) {
	if wg == nil {
		run()
		return
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		run()
	}()
}

func (s *Server) notifyParent(ctx context.Context, wg *sync.WaitGroup, hc HarnessCommand) {
	runner := s.wakeRunner()
	runDetachedWhenTracked(wg, func() { _ = runner.RunResume(ctx, hc) })
}

func (s *Server) reportChildrenUnlessReporting(ctx context.Context, wg *sync.WaitGroup, jobID string, now time.Time) {
	key := "child report " + jobID
	if s.isWaking(key) {
		return
	}
	s.setWaking(key, true)
	runDetachedWhenTracked(wg, func() {
		defer s.setWaking(key, false)
		if err := s.reportFinishedChildren(ctx, jobID, now); err != nil {
			s.logf("job %s: report child sessions: %v", jobID, err)
		}
	})
}

func (s *Server) ProcessWakes(ctx context.Context) error {
	return s.processWakes(ctx, nil)
}

func (s *Server) processWakes(ctx context.Context, wg *sync.WaitGroup) error {
	jobs, err := s.Store.JobsNeedingWake(ctx)
	if err != nil {
		return err
	}
	now := s.Store.nowTime()
	for _, j := range jobs {
		if j.Host == "" {
			s.reportChildrenUnlessReporting(ctx, wg, j.ID, now)
		}
		sess, err := s.Store.GetSession(ctx, j.ParentSessionID)
		if err != nil {
			continue
		}
		marked, err := s.Store.MarkJobWakeSent(ctx, j.ID)
		if err != nil || !marked {
			continue
		}
		exitCode := -1
		if j.ExitCode.Valid {
			exitCode = int(j.ExitCode.Int64)
		}
		if gone, _ := SessionCacheGone(sess, now); gone {
			firstPrompt := sess.FirstPrompt
			if firstPrompt == "" && sess.Transcript != "" {
				if sum, parseErr := ParseTranscript(sess.Harness, sess.Transcript, now, 0, false); parseErr == nil {
					firstPrompt = sum.FirstPrompt
				}
			}
			dir := sess.Cwd
			if dir == "" {
				dir = j.Cwd
			}
			msg := fmt.Sprintf(
				"Previous session %s cache expired. Continuing in a fresh session.\nFirst prompt: %s\nDirectory: %s\nOld transcript: %s\nJob ID: %s\nJob status: %s (exit %d)\nResult: %s",
				sess.ID, firstPrompt, dir, sess.Transcript, j.ID, j.Status, exitCode, j.Result,
			)
			hc, err := s.freshStartCommand(ctx, sess, msg, now)
			if err != nil {
				s.recordWakeFailure(ctx, j.Namespace, sess, j.ID, j.Tier, err, now)
				continue
			}
			_ = s.Store.RecordMessage(ctx, j.Namespace, sess.ID, j.ID, "fresh_start", msg)
			_, _ = s.Store.RecordEvent(ctx, Event{
				Namespace: j.Namespace,
				SessionID: sess.ID,
				JobID:     j.ID,
				Harness:   sess.Harness,
				Tier:      j.Tier,
				Kind:      EventWakeDecision,
				Reason:    "fresh_start",
				CreatedAt: now.Unix(),
			})
			s.notifyParent(ctx, wg, hc)
			continue
		}
		msg := fmt.Sprintf("Job %s %s (exit %d)", j.ID, j.Status, exitCode)
		if j.Result != "" {
			msg += ": " + j.Result
		}
		hc, err := BuildResumeCommand(s.Config, sess, msg, "")
		if err != nil {
			s.recordWakeFailure(ctx, j.Namespace, sess, j.ID, j.Tier, err, now)
			continue
		}
		_ = s.Store.RecordMessage(ctx, j.Namespace, sess.ID, j.ID, "wake", msg)
		_, _ = s.Store.RecordEvent(ctx, Event{
			Namespace: j.Namespace,
			SessionID: sess.ID,
			JobID:     j.ID,
			Harness:   sess.Harness,
			Tier:      j.Tier,
			Kind:      EventWakeDecision,
			Reason:    "wake",
			CreatedAt: now.Unix(),
		})
		_ = s.Store.IncrementSessionWakeup(ctx, sess.ID)
		s.notifyParent(ctx, wg, hc)
	}
	return nil
}

func (s *Server) reportFinishedChildren(ctx context.Context, jobID string, now time.Time) error {
	children, err := s.Store.listUnreportedChildSessions(ctx, jobID)
	if err != nil {
		return err
	}
	var failures []error
	for _, child := range children {
		if child.Outcome == OutcomeTrivial && transcriptSize(child.Transcript) <= child.SummaryOffset {
			continue
		}
		_, _, err := SummarizeSession(ctx, s.Store, s.Config, nil, child.ID, SummarizeOptions{
			DBPath:     s.Store.Path,
			Trigger:    "exit",
			Now:        now,
			WakeRunner: s.wakeRunner(),
		})
		failures = append(failures, err)
	}
	return errors.Join(failures...)
}

func (s *Server) freshStartCommand(ctx context.Context, sess Session, prompt string, now time.Time) (HarnessCommand, error) {
	if sess.Model != "" {
		return BuildStartCommand(sess.Harness, sess.Model, "", prompt, "", s.Config)
	}
	readings, err := s.Store.ListUsageReadings(ctx)
	if err != nil {
		return HarnessCommand{}, err
	}
	launch, err := SelectLaunch(s.Config, sess.Harness, readings, now, TierCheap)
	if err != nil {
		return HarnessCommand{}, err
	}
	hc, err := BuildStartCommand(sess.Harness, launch.Model, "", prompt, "", s.Config)
	if err != nil {
		return HarnessCommand{}, err
	}
	accountEnv, err := AccountEnv(ctx, s.Config, launch.Account)
	if err != nil {
		return HarnessCommand{}, err
	}
	hc.Env = slices.Concat(accountEnv, hc.Env, launch.Env)
	return hc, nil
}

func (s *Server) recordWakeFailure(ctx context.Context, namespace string, sess Session, jobID, tier string, cause error, now time.Time) {
	_, _ = s.Store.RecordEvent(ctx, Event{
		Namespace: namespace,
		SessionID: sess.ID,
		JobID:     jobID,
		Harness:   sess.Harness,
		Tier:      tier,
		Kind:      EventWakeDecision,
		Reason:    cause.Error(),
		CreatedAt: now.Unix(),
	})
}

func (s *Server) ProcessIdlePings(ctx context.Context) error {
	return s.processIdlePings(ctx, nil)
}

func (s *Server) processIdlePings(ctx context.Context, wg *sync.WaitGroup) error {
	warmAfter := s.Config.WarmAfterMinutes
	if warmAfter <= 0 {
		warmAfter = DefaultWarmAfterMinutes
	}
	threshold := time.Duration(warmAfter) * time.Minute
	now := s.Store.nowTime()
	if !s.lastIdlePingCheck.IsZero() && now.Sub(s.lastIdlePingCheck) < s.workerCheckInterval() {
		return nil
	}
	s.lastIdlePingCheck = now

	sessions, err := s.Store.ListSessionsAwaitingJobs(ctx)
	if err != nil {
		return err
	}
	for _, sess := range sessions {
		entryCount := sess.LastEntryCount
		lastEntryAt := time.Time{}
		if sess.LastEntryAt > 0 {
			lastEntryAt = time.Unix(sess.LastEntryAt, 0)
		}
		if sess.Transcript != "" {
			sum, err := ParseTranscript(sess.Harness, sess.Transcript, now, sess.StuckClearedCount, sess.State == StateStuck)
			if err == nil {
				entryCount = sum.EntryCount
				if !sum.LastEntryAt.IsZero() {
					lastEntryAt = sum.LastEntryAt
				}
			}
		}
		if lastEntryAt.IsZero() {
			continue
		}
		if now.Sub(lastEntryAt) < threshold {
			continue
		}
		if gone, _ := SessionCacheGone(sess, now); gone {
			continue
		}
		lastEntryUnix := lastEntryAt.Unix()
		if sess.LastPingAt > 0 && entryCount <= sess.LastPingEntryCount && lastEntryUnix <= sess.LastPingEntryAt {
			if now.Sub(time.Unix(sess.LastPingAt, 0)) < threshold {
				continue
			}
		}
		if err := s.Store.MarkSessionPinged(ctx, sess.ID, entryCount, lastEntryUnix); err != nil {
			continue
		}
		msg := "Ping: waiting on an unfinished job. Please give a short reply."
		hc, err := BuildResumeCommand(s.Config, sess, msg, "")
		if err != nil {
			s.recordWakeFailure(ctx, sess.Namespace, sess, "", "", err, now)
			continue
		}
		_ = s.Store.RecordMessage(ctx, sess.Namespace, sess.ID, "", "ping", msg)
		_ = s.Store.IncrementSessionWakeup(ctx, sess.ID)
		s.notifyParent(ctx, wg, hc)
	}
	return nil
}

func (s *Server) CheckRunningWorkers(ctx context.Context) error {
	now := s.Store.nowTime()
	interval := s.workerCheckInterval()
	if !s.lastWorkerCheck.IsZero() && now.Sub(s.lastWorkerCheck) < interval {
		return nil
	}
	s.lastWorkerCheck = now

	sessions, err := s.Store.ListActiveChildSessions(ctx, now.Add(-DefaultActiveWorkerWindow))
	if err != nil {
		return err
	}
	for _, sess := range sessions {
		transcript := sess.Transcript
		if transcript == "" {
			transcript = FindTranscript(sess.Harness, sess.ID)
			if transcript != "" {
				_ = s.Store.UpdateSessionTranscript(ctx, sess.ID, transcript)
			}
		}
		state := sess.State
		lastAction := sess.LastAction
		lastEntryAt := sess.LastEntryAt
		lastEntryCount := sess.LastEntryCount
		hasSuccess := false
		if transcript != "" {
			if sum, err := ParseTranscript(sess.Harness, transcript, now, sess.StuckClearedCount, sess.State == StateStuck); err == nil {
				state = sum.State
				lastAction = sum.LastAction
				lastEntryCount = sum.EntryCount
				if !sum.LastEntryAt.IsZero() {
					lastEntryAt = sum.LastEntryAt.Unix()
				}
				hasSuccess = sum.HasSuccessfulToolResult
			}
		}
		state = inactiveWhenGone(sess, state)
		if sess.StartedByRel && SessionProcessExited(sess) {
			if hasSuccess {
				state = StateEnded
			} else {
				state = StateGaveUp
			}
		}
		_ = s.Store.UpdateSessionCheck(ctx, sess.ID, lastAction, state, lastEntryAt, lastEntryCount)
		if state != StateStuck && state != StateGaveUp {
			continue
		}
		marked, err := s.Store.MarkSessionStuckNotified(ctx, sess.ID)
		if err != nil || !marked {
			continue
		}
		action := lastAction
		if action == "" {
			action = "unknown"
		}
		body := fmt.Sprintf("Worker session %s is %s (last action: %s).", sess.ID, state, action)
		_, _ = s.Store.SendMessage(ctx, sess.Namespace, sess.ID, sess.ParentSessionID, sess.JobID, "stuck", body)
		_, _ = s.Store.RecordEvent(ctx, Event{
			Namespace: sess.Namespace,
			SessionID: sess.ID,
			JobID:     sess.JobID,
			Harness:   sess.Harness,
			Kind:      EventStuckDetected,
			Reason:    state + ": " + action,
			CreatedAt: now.Unix(),
		})
	}
	return nil
}

func WakeSessionForMessage(ctx context.Context, store *Store, cfg Config, wr ResumeRunner, sess Session, msg Message, now time.Time) error {
	if sess.Harness == HarnessCodex {
		return nil
	}
	gone, _ := SessionCacheGone(sess, now)
	leftForHooks := sess.Kind == KindInteractive && (sess.Harness == HarnessClaude || sess.Harness == HarnessAgy)
	if !gone && leftForHooks {
		return nil
	}
	payload, err := wakePayload(store, msg)
	if err != nil {
		return err
	}
	if !gone && transcriptSaysWorking(sess, now) {
		return nil
	}
	if wr == nil {
		wr = ExecResumeRunner{}
	}
	if err := launchWake(ctx, store, cfg, wr, sess, payload, headlessTransport(gone), now); err != nil {
		return err
	}
	return store.MarkMessageDelivered(ctx, msg.ID)
}

type cappedBuffer struct {
	mu    sync.Mutex
	buf   bytes.Buffer
	limit int
}

func (c *cappedBuffer) Write(p []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.limit <= 0 {
		return c.buf.Write(p)
	}
	remaining := c.limit - c.buf.Len()
	if remaining > 0 {
		if len(p) > remaining {
			_, _ = c.buf.Write(p[:remaining])
		} else {
			_, _ = c.buf.Write(p)
		}
	}
	return len(p), nil
}

func (c *cappedBuffer) String() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.buf.String()
}

type rateLimitWriter struct {
	account   string
	harness   string
	jobID     string
	sessionID string
	store     *Store
	inner     *cappedBuffer
	mu        sync.Mutex
	partial   []byte

	finalAnswer string
	reuseLine   string
	sawEvent    bool
}

func (w *rateLimitWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.partial = append(w.partial, p...)
	for {
		idx := bytes.IndexByte(w.partial, '\n')
		if idx < 0 {
			break
		}
		line := string(w.partial[:idx])
		w.partial = w.partial[idx+1:]
		w.processLine(line)
	}
	if w.harness == "" {
		return w.inner.Write(p)
	}
	return len(p), nil
}

func (w *rateLimitWriter) Flush() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if len(w.partial) > 0 {
		w.processLine(string(w.partial))
		w.partial = nil
	}
}

func (w *rateLimitWriter) processLine(line string) {
	if w.harness != "" {
		text, isEvent, keep := plainOutputLine(line)
		w.sawEvent = w.sawEvent || isEvent
		if keep {
			_, _ = w.inner.Write([]byte(text + "\n"))
		}
	}
	if summary, ok := reuseSummaryLine(line); ok {
		w.reuseLine = summary
	}
	if answer, ok := harnessFinalAnswer(w.harness, line); ok {
		w.finalAnswer = answer
	}
	if w.harness == HarnessClaude && w.account != "" {
		if readings, ok := ParseClaudeRateLimitEvent(w.account, line, w.store.nowTime()); ok {
			for _, r := range readings {
				_ = w.store.RecordUsageReading(context.Background(), r)
			}
		}
	}
	if u, ok := ParseHarnessUsageLine(w.harness, line); ok {
		if w.jobID != "" {
			_ = w.store.RecordJobUsage(context.Background(), w.jobID, u)
		}
		if w.sessionID != "" {
			_ = w.store.RecordSessionUsage(context.Background(), w.sessionID, u)
		}
	}
}
