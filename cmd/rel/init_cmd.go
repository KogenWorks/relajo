package main

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/KogenWorks/relajo/runner"
	"github.com/spf13/cobra"
)

const (
	summaryPass = "pass: "
	summaryFail = "fail: "

	alreadySetUp = "already set up"
)

type firstRunSetup struct {
	opts     *appOpts
	report   *runner.Report
	hostName string
	dryRun   bool
	service  bool
	home     string
	relBin   string
	failures int
}

func (s *firstRunSetup) pass(path, message string) {
	s.report.Note(path, summaryPass+message)
}

func (s *firstRunSetup) fail(path string, err error) {
	s.failures++
	s.report.Error(path, summaryFail+err.Error())
}

func initCmd(opts *appOpts) *cobra.Command {
	var hostName string
	var dryRun, noService bool
	cmd := &cobra.Command{
		Use:   "init",
		Short: "Set up this machine: config, host probe, harness hooks and MCP, background service, first session scan",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			home, err := os.UserHomeDir()
			if err != nil {
				return opts.fail("init", err.Error())
			}
			relBin, err := os.Executable()
			if err != nil {
				return opts.fail("init", err.Error())
			}
			setup := &firstRunSetup{
				opts:     opts,
				report:   opts.report(opts.out),
				hostName: hostName,
				dryRun:   dryRun,
				service:  !noService,
				home:     home,
				relBin:   relBin,
			}
			return setup.run(cmd.Context())
		},
	}
	cmd.Flags().StringVar(&hostName, "host", "", "host name override for snapshot and capabilities")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "report planned changes without modifying any file")
	cmd.Flags().BoolVar(&noService, "no-service", false, "do not install the background service that runs queued jobs")
	return cmd
}

func (s *firstRunSetup) run(ctx context.Context) error {
	if s.dryRun {
		s.planLocalState()
	} else {
		s.setUpLocalState(ctx)
	}
	for _, harness := range []string{runner.HarnessClaude, runner.HarnessCodex, runner.HarnessAgy} {
		s.wireHarness(harness)
	}
	if s.service {
		s.setUpService(ctx)
	}
	if s.dryRun {
		found := len(runner.ScanTranscriptsInHome(s.home))
		s.report.Note("scan", fmt.Sprintf("would scan harness transcript directories (transcripts=%d)", found))
	} else {
		s.scan(ctx)
	}
	switch {
	case s.failures > 0:
		s.report.Error("ready", fmt.Sprintf("%s%d steps failed", summaryFail, s.failures))
	case s.dryRun:
		s.report.Note("ready", "dry run, nothing was changed")
	default:
		s.pass("ready", "setup complete")
	}
	if err := s.report.Flush(); err != nil {
		return err
	}
	if s.failures > 0 {
		return errReported
	}
	return nil
}

func (s *firstRunSetup) planLocalState() {
	cfg, err := runner.LoadConfig("")
	if err != nil {
		s.fail("config", err)
		return
	}
	_, err = os.Stat(cfg.Path)
	switch {
	case err == nil:
		s.report.Note("config", "would keep existing "+cfg.Path)
	case errors.Is(err, fs.ErrNotExist):
		s.report.Note("config", "would create "+cfg.Path)
	default:
		s.fail("config", err)
	}
	s.report.Note("host", "would probe host capabilities and save the snapshot")
	for _, harness := range configuredHarnesses(cfg) {
		s.report.Note("capability:"+harness, "would register if missing")
	}
}

func (s *firstRunSetup) setUpLocalState(ctx context.Context) {
	cfg, err := runner.LoadConfig("")
	if err != nil {
		s.fail("config", err)
		return
	}
	created, err := runner.InitConfigFile(cfg.Path)
	if err != nil {
		s.fail("config", err)
		return
	}
	if created {
		s.pass("config", "created "+cfg.Path)
	} else {
		s.pass("config", "kept existing "+cfg.Path)
	}
	cfg, _, store, err := s.opts.openEnv()
	if err != nil {
		s.fail("host", err)
		return
	}
	defer store.Close()
	snap, err := runner.HostProber{Host: s.hostName}.Probe(ctx)
	if err != nil {
		s.fail("host", err)
		return
	}
	caps, err := runner.SaveHostProbe(ctx, store, cfg, snap)
	if err != nil {
		s.fail("host:"+snap.Host, err)
		return
	}
	addHostSnapshotNotes(s.report, snap, caps)
	s.registerHarnessCapabilities(ctx, cfg, store)
}

func (s *firstRunSetup) registerHarnessCapabilities(ctx context.Context, cfg runner.Config, store *runner.Store) {
	for _, harness := range configuredHarnesses(cfg) {
		path := "capability:" + harness
		if err := store.EnsureCapability(ctx, harness); err != nil {
			s.fail(path, err)
			continue
		}
		capability, err := store.GetLocalCapability(ctx, harness)
		if err != nil {
			s.fail(path, err)
			continue
		}
		s.report.Note(path, fmt.Sprintf("max=%d", capability.MaxConcurrent))
	}
}

func configuredHarnesses(cfg runner.Config) []string {
	var configured []string
	for _, harness := range []string{runner.HarnessClaude, runner.HarnessCodex, runner.HarnessAgy} {
		_, lookErr := exec.LookPath(harness)
		usedByTier := slices.ContainsFunc(cfg.TierNames(), func(name string) bool {
			return slices.ContainsFunc(cfg.Tiers[name].Options(), func(option runner.Candidate) bool { return option.Harness == harness })
		})
		if lookErr == nil || usedByTier {
			configured = append(configured, harness)
		}
	}
	return configured
}

func (s *firstRunSetup) wireHarness(harness string) {
	if _, err := exec.LookPath(harness); err != nil {
		s.report.Note(harness, "not detected, skipped")
		return
	}
	outcomes := []string{"detected"}
	failed := false
	apply := func(component string, plan func() (*runner.ConfigChange, error)) {
		outcome, err := s.applyChange(plan)
		if err != nil {
			failed = true
			s.fail(harness, fmt.Errorf("%s: %w", component, err))
			return
		}
		outcomes = append(outcomes, component+" "+outcome)
	}
	if runner.HarnessSupportsHooks(harness) {
		apply("hooks", func() (*runner.ConfigChange, error) {
			return runner.PlanGlobalHooks(s.home, harness, s.relBin, s.opts.dbPath)
		})
	} else {
		outcomes = append(outcomes, "hooks not supported by rel")
	}
	apply("mcp", func() (*runner.ConfigChange, error) {
		return runner.PlanMCPRegistration(s.home, harness, s.relBin, s.opts.dbPath)
	})
	message := strings.Join(outcomes, "; ")
	switch {
	case s.dryRun:
		s.report.Note(harness, message)
	case !failed:
		s.pass(harness, message)
	}
}

func (s *firstRunSetup) applyChange(plan func() (*runner.ConfigChange, error)) (string, error) {
	change, err := plan()
	if err != nil {
		return "", err
	}
	if change == nil {
		return alreadySetUp, nil
	}
	if s.dryRun {
		if change.NeedsBackup() {
			return "would back up and update " + change.Path, nil
		}
		return "would create " + change.Path, nil
	}
	backupPath, err := change.Apply(time.Now())
	if err != nil {
		return "", err
	}
	if backupPath != "" {
		return fmt.Sprintf("updated %s (backup %s)", change.Path, backupPath), nil
	}
	return "created " + change.Path, nil
}

func (s *firstRunSetup) scan(ctx context.Context) {
	_, _, store, err := s.opts.openEnv()
	if err != nil {
		s.fail("scan", err)
		return
	}
	defer store.Close()
	host, err := os.Hostname()
	if err != nil {
		s.fail("scan", err)
		return
	}
	indexed, err := runner.ScanAndIndexSessions(ctx, store, s.home, s.opts.namespace, host, time.Now())
	if err != nil {
		s.fail("scan", err)
		return
	}
	s.pass("scan", fmt.Sprintf("indexed=%d", indexed))
}

func (s *firstRunSetup) serviceSpec() (runner.ServiceSpec, error) {
	dbPath := s.opts.dbPath
	if dbPath != "" {
		absolute, err := filepath.Abs(dbPath)
		if err != nil {
			return runner.ServiceSpec{}, err
		}
		dbPath = absolute
	}
	path, _ := os.LookupEnv("PATH")
	return runner.ServiceSpec{GOOS: runtime.GOOS, Home: s.home, RelBin: s.relBin, DBPath: dbPath, Path: path, UID: os.Getuid()}, nil
}

func (s *firstRunSetup) setUpService(ctx context.Context) {
	spec, err := s.serviceSpec()
	if err != nil {
		s.fail("service", err)
		return
	}
	outcome, err := s.applyChange(spec.Plan)
	if err != nil {
		s.fail("service", err)
		return
	}
	definition, err := spec.DefinitionPath()
	if err != nil {
		s.fail("service", err)
		return
	}
	message := fmt.Sprintf("%s: %s; %s", definition, outcome, spec.Summary())
	oldDefinition, err := spec.OldDefinitionPath()
	if err != nil {
		s.fail("service", err)
		return
	}
	if s.dryRun {
		if oldDefinition != "" {
			message += "; would remove " + oldDefinition
		}
		s.report.Note("service", message)
		return
	}
	if oldDefinition != "" {
		message += "; removed " + oldDefinition
	}
	account, err := user.Current()
	if err != nil {
		s.fail("service", err)
		return
	}
	if filepath.Clean(account.HomeDir) != filepath.Clean(s.home) {
		if err := spec.RemoveOldDefinition(); err != nil {
			s.fail("service", err)
			return
		}
		s.pass("service", message+"; not activated because HOME is not this account's home directory")
		return
	}
	warnings, err := spec.Activate(ctx, runner.ExecCommandRunner{}, outcome != alreadySetUp)
	if err != nil {
		s.fail("service", err)
		return
	}
	for _, warning := range warnings {
		s.report.Warning("service", warning)
	}
	s.pass("service", message+"; active")
}
