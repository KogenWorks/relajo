package main

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/KogenWorks/relajo/runner"
	"github.com/spf13/cobra"
)

var version = "dev"

const (
	executorPollInterval = time.Second
	sshCloseTimeout      = 5 * time.Second
)

const rootDescription = `rel is a local-first tool for running, delegating and tracking AI agent
sessions across harnesses (Claude Code, Codex, Antigravity) and your own
machines, for any kind of work.

It is at an early stage: expect rough edges and breaking changes.

Quickstart:
  1. Install from source, in a clone of the repository:  sh scripts/install.sh
  2. Set up this machine:  rel init  (preview with rel init --dry-run)
  3. Check it:  rel sessions list, then chat in your harness as usual
  4. Or open an interactive session through rel:  rel sessions open claude

Optional, for more machines: add [hosts.<name>] sections with ssh and
capabilities to ~/.config/relajo/config.toml.`

type appOpts struct {
	dbPath    string
	namespace string
	jsonl     bool
	out       io.Writer
	errOut    io.Writer
}

func (o *appOpts) report(target io.Writer) *runner.Report {
	return &runner.Report{
		JSONL: o.jsonl,
		Out:   target,
	}
}

func (o *appOpts) fail(path, msg string) error {
	r := o.report(o.out)
	r.Error(path, msg)
	_ = r.Flush()
	return errReported
}

var errReported = errors.New("reported")

func requirePromptOrPointToOpen(_ *cobra.Command, args []string) error {
	if len(args) >= 2 {
		return nil
	}
	harness := "<claude|codex|agy>"
	if len(args) == 1 {
		harness = args[0]
	}
	return fmt.Errorf("a prompt is required; for an interactive session run rel sessions open %s", harness)
}

type exitCodeError struct {
	code int
}

func (e exitCodeError) Error() string { return errReported.Error() }
func (e exitCodeError) Unwrap() error { return errReported }

func (o *appOpts) openEnv() (runner.Config, string, *runner.Store, error) {
	cfg, err := runner.LoadConfig("")
	if err != nil {
		return cfg, "", nil, err
	}
	dbPath, store, err := o.openStore(cfg)
	return cfg, dbPath, store, err
}

func (o *appOpts) openStore(cfg runner.Config) (string, *runner.Store, error) {
	dbPath, err := runner.ResolveDBPath(o.dbPath, cfg)
	if err != nil {
		return "", nil, err
	}
	store, err := runner.OpenStore(dbPath)
	if err != nil {
		return "", nil, err
	}
	store.AliasPeers = &runner.AliasPeers{Hosts: cfg.Hosts, SSH: runner.ExecSSHRunner{}, Warnings: o.errOut}
	return dbPath, store, nil
}

func (o *appOpts) openEnvHeldUntilExit() (runner.Config, *runner.Store, error) {
	cfg, _, store, err := o.openEnv()
	return cfg, store, err
}

func (o *appOpts) relajoMCPOption(cfg runner.Config) (runner.StartOption, error) {
	relBinary, err := os.Executable()
	if err != nil {
		return nil, err
	}
	dbPath, err := runner.ResolveDBPath(o.dbPath, cfg)
	if err != nil {
		return nil, err
	}
	if dbPath, err = filepath.Abs(dbPath); err != nil {
		return nil, err
	}
	return runner.WithRelajoMCP(relBinary, dbPath), nil
}

func (o *appOpts) selectLaunch(ctx context.Context, harness string, tierNames ...string) (runner.LaunchSelection, error) {
	cfg, _, store, err := o.openEnv()
	if err != nil {
		return runner.LaunchSelection{}, err
	}
	defer store.Close()
	readings, err := store.ListUsageReadings(ctx)
	if err != nil {
		return runner.LaunchSelection{}, err
	}
	return runner.SelectLaunch(cfg, harness, readings, time.Now(), tierNames...)
}

func (o *appOpts) inspectOnOwningHost(ctx context.Context, store *runner.Store, cfg runner.Config, sess runner.Session, remoteArgs []string) (bool, error) {
	output, remote, err := runner.InspectOnOwningHost(ctx, store, nil, cfg, sess, remoteArgs)
	if err != nil {
		return true, o.fail(sess.ID, err.Error())
	}
	if !remote {
		return false, nil
	}
	_, err = o.out.Write(output)
	return true, err
}

func writeJSON(out io.Writer, value any) error {
	encoder := json.NewEncoder(out)
	encoder.SetEscapeHTML(false)
	return encoder.Encode(value)
}

func printVersion(opts *appOpts) error {
	r := opts.report(opts.out)
	r.Note("rel", "version "+version)
	return r.Flush()
}

func command(opts *appOpts) *cobra.Command {
	var showVersion bool
	root := &cobra.Command{
		Use:           "rel",
		Short:         "Run, delegate and track AI agent sessions across harnesses and your own machines",
		Long:          rootDescription,
		SilenceUsage:  true,
		SilenceErrors: true,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if showVersion {
				return printVersion(opts)
			}
			return cmd.Help()
		},
	}
	root.PersistentFlags().StringVar(&opts.dbPath, "db", "", "path to SQLite database")
	root.PersistentFlags().StringVar(&opts.namespace, "namespace", runner.DefaultNamespace, "namespace for sessions and jobs")
	root.PersistentFlags().BoolVar(&opts.jsonl, "jsonl", false, "emit findings as JSON Lines")
	root.Flags().BoolVar(&showVersion, "version", false, "print rel version")

	root.AddCommand(versionCmd(opts))
	root.AddCommand(initCmd(opts))
	root.AddCommand(fleetCmd(opts))
	root.AddCommand(hostCmd(opts))
	root.AddCommand(capabilityCmd(opts))
	root.AddCommand(jobCmd(opts))
	root.AddCommand(sessionsCmd(opts))
	root.AddCommand(messageCmd(opts))
	root.AddCommand(meterCmd(opts))
	root.AddCommand(hookCmd(opts))
	root.AddCommand(commitmentCmd(opts))
	root.AddCommand(guardCmd(opts))
	root.AddCommand(statsCmd(opts))
	root.AddCommand(reviewCmd(opts))
	root.AddCommand(checkCmd(opts))
	root.AddCommand(serveCmd(opts))
	root.AddCommand(mcpCmd(opts))
	return root
}

func versionCmd(opts *appOpts) *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "Print rel version",
		Args:  cobra.NoArgs,
		RunE: func(_ *cobra.Command, _ []string) error {
			return printVersion(opts)
		},
	}
}

func addHostSnapshotNotes(r *runner.Report, snap runner.HostSnapshot, caps []runner.Capability) {
	r.Note("host:"+snap.Host, fmt.Sprintf("os=%s arch=%s cpu_cores=%d total_memory_bytes=%d free_disk_bytes=%d agent_clis=%s runtimes=%s probed_at=%d",
		snap.OS, snap.Arch, snap.CPUCores, snap.TotalMemoryBytes, snap.FreeDiskBytes,
		strings.Join(snap.AgentCLIs, ","), strings.Join(snap.Runtimes, ","), snap.ProbedAt))
	for _, c := range caps {
		r.Note("capability:"+c.Host+":"+c.Name, fmt.Sprintf("host=%s max=%d", c.Host, c.MaxConcurrent))
	}
}

func runHostProbe(cmd *cobra.Command, opts *appOpts, hostName string) error {
	cfg, _, store, err := opts.openEnv()
	if err != nil {
		return opts.fail("host", err.Error())
	}
	defer store.Close()
	prober := runner.HostProber{Host: hostName}
	snap, err := prober.Probe(cmd.Context())
	if err != nil {
		return opts.fail("host", err.Error())
	}
	caps, err := runner.SaveHostProbe(cmd.Context(), store, cfg, snap)
	if err != nil {
		return opts.fail("host:"+snap.Host, err.Error())
	}
	r := opts.report(opts.out)
	addHostSnapshotNotes(r, snap, caps)
	return r.Flush()
}

func hostCmd(opts *appOpts) *cobra.Command {
	hc := &cobra.Command{
		Use:   "host",
		Short: "Inspect and probe host capabilities",
	}
	var hostName string
	probeCmd := &cobra.Command{
		Use:   "probe",
		Short: "Probe this host and refresh its capability snapshot",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runHostProbe(cmd, opts, hostName)
		},
	}
	probeCmd.Flags().StringVar(&hostName, "host", "", "host name override for snapshot and capabilities")
	hc.AddCommand(probeCmd)
	hc.AddCommand(hostListCmd(opts))
	return hc
}

func capabilityCmd(opts *appOpts) *cobra.Command {
	capCmd := &cobra.Command{
		Use:   "capability",
		Short: "Manage worker capabilities",
	}
	var maxConcurrent int
	var hostName string
	addCmd := &cobra.Command{
		Use:   "add <name>",
		Short: "Add or update a capability",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			name := args[0]
			if maxConcurrent < 1 {
				return opts.fail("capability:"+name, fmt.Sprintf("max must be at least 1, got %d", maxConcurrent))
			}
			_, _, store, err := opts.openEnv()
			if err != nil {
				return opts.fail("capability:"+name, err.Error())
			}
			defer store.Close()
			if err := store.AddHostCapability(cmd.Context(), hostName, name, maxConcurrent); err != nil {
				return opts.fail("capability:"+name, err.Error())
			}
			r := opts.report(opts.out)
			if hostName != "" {
				r.Note("capability:"+hostName+":"+name, fmt.Sprintf("host=%s max=%d", hostName, maxConcurrent))
			} else {
				r.Note("capability:"+name, fmt.Sprintf("max=%d", maxConcurrent))
			}
			return r.Flush()
		},
	}
	addCmd.Flags().IntVar(&maxConcurrent, "max", 0, "maximum concurrent jobs")
	addCmd.Flags().StringVar(&hostName, "host", "", "host name to scope the capability to")
	_ = addCmd.MarkFlagRequired("max")
	capCmd.AddCommand(addCmd)
	capCmd.AddCommand(capabilityListCmd(opts))
	return capCmd
}

func jobCmd(opts *appOpts) *cobra.Command {
	jc := &cobra.Command{
		Use:   "job",
		Short: "Manage jobs",
	}

	var capName, parentID, tierName, sessionID, cwd string
	var idempotent, attachTar bool
	var depth int
	var attachments, checks []string
	addCmd := &cobra.Command{
		Use:   "add -- <command>",
		Short: "Queue a job",
		Args:  cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if capName == "" {
				return opts.fail("job", "capability is required")
			}
			cfg, dbPath, store, err := opts.openEnv()
			if err != nil {
				return opts.fail("job", err.Error())
			}
			defer store.Close()
			_, _ = store.ReapExpiredLeases(cmd.Context())

			if !cmd.Flags().Changed("parent") {
				if parentID, err = runner.CallerSessionFromEnv(cmd.Context(), store, os.LookupEnv); err != nil {
					return opts.fail("job", err.Error())
				}
			}
			route, err := runner.Spawner{Store: store, Config: cfg}.Route(cmd.Context(), capName, "")
			if err != nil {
				return opts.fail("job", err.Error())
			}
			if route.Remote {
				host := route.Host
				remoteID, err := runner.DispatchRemoteJob(cmd.Context(), nil, host, runner.RemoteJobParams{
					Namespace:  opts.namespace,
					Capability: capName,
					Command:    args,
					Cwd:        cwd,
					Idempotent: idempotent,
					Tier:       tierName,
					Depth:      depth,
					SessionID:  sessionID,
					Attach:     attachments,
				})
				if err != nil {
					return opts.fail("job", err.Error())
				}
				j, err := store.AddJob(cmd.Context(), runner.AddJobParams{
					ID:              remoteID,
					Namespace:       opts.namespace,
					Capability:      capName,
					Command:         args,
					Cwd:             cwd,
					Host:            host.Name,
					Idempotent:      idempotent,
					ParentSessionID: parentID,
					SessionID:       sessionID,
					Tier:            tierName,
					Depth:           depth,
				})
				if err != nil {
					return opts.fail("job", err.Error())
				}
				_, err = fmt.Fprintln(opts.out, j.ID)
				return err
			}

			params := runner.AddJobParams{
				Namespace:       opts.namespace,
				Capability:      capName,
				Command:         args,
				Cwd:             cwd,
				Idempotent:      idempotent,
				ParentSessionID: parentID,
				SessionID:       sessionID,
				Tier:            tierName,
				Depth:           depth,
				Checks:          checks,
			}
			if attachTar || len(attachments) > 0 {
				jobID, err := runner.NewID("job")
				if err != nil {
					return opts.fail("job", err.Error())
				}
				attachDir := runner.JobAttachmentsDir(dbPath, jobID)
				if attachTar {
					if err := runner.ExtractAttachmentsTar(attachDir, os.Stdin); err != nil {
						return opts.fail("job", err.Error())
					}
				}
				if len(attachments) > 0 {
					if err := runner.CopyLocalAttachments(attachDir, attachments); err != nil {
						return opts.fail("job", err.Error())
					}
				}
				params.ID = jobID
				params.AttachmentsDir = attachDir
			}
			j, err := store.AddJob(cmd.Context(), params)
			if err != nil {
				return opts.fail("job", err.Error())
			}
			_, err = fmt.Fprintln(opts.out, j.ID)
			return err
		},
	}
	addCmd.Flags().StringVar(&capName, "capability", "", "capability name")
	addCmd.Flags().StringVar(&cwd, "cwd", "", "working directory for the job")
	addCmd.Flags().StringArrayVar(&attachments, "attach", nil, "file to attach into RELAJO_ATTACHMENTS (repeatable)")
	addCmd.Flags().StringArrayVar(&checks, "check", nil, "verification command to run when the job's session stops (repeatable)")
	addCmd.Flags().BoolVar(&attachTar, "attach-tar", false, "read attached files as a tar stream from stdin")
	addCmd.Flags().BoolVar(&idempotent, "idempotent", false, "re-queue on lease expiry")
	addCmd.Flags().StringVar(&parentID, "parent", "", "parent session id (default: the calling session)")
	addCmd.Flags().StringVar(&tierName, "tier", "", "tier name")
	addCmd.Flags().IntVar(&depth, "depth", 0, "spawn depth")
	addCmd.Flags().StringVar(&sessionID, "session", "", "session id")
	_ = addCmd.MarkFlagRequired("capability")

	var listLimit int
	var listFull, listJSON bool
	var listStatus string
	listStatuses := []string{
		runner.JobStatusQueued,
		runner.JobStatusRunning,
		runner.JobStatusFinished,
		runner.JobStatusFailed,
		runner.JobStatusUnreachable,
	}
	listCmd := &cobra.Command{
		Use:   "list",
		Short: "List jobs",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			filterByStatus := cmd.Flags().Changed("status")
			if filterByStatus && !slices.Contains(listStatuses, listStatus) {
				return opts.fail("job", fmt.Sprintf("unknown status %q: accepted values are %s", listStatus, strings.Join(listStatuses, ", ")))
			}
			cfg, _, store, err := opts.openEnv()
			if err != nil {
				return opts.fail("job", err.Error())
			}
			defer store.Close()
			_, _ = store.ReapExpiredLeases(cmd.Context())
			filterNS := ""
			if cmd.Flags().Changed("namespace") {
				filterNS = opts.namespace
			}
			jobs, err := store.ListJobs(cmd.Context(), filterNS)
			if err != nil {
				return opts.fail("job", err.Error())
			}
			slices.Reverse(jobs)
			var pollProblems []string
			if filterByStatus {
				pollProblems, err = runner.SyncRemoteJobs(cmd.Context(), store, cfg, nil, jobs)
				if err != nil {
					return opts.fail("job", err.Error())
				}
				jobs = slices.DeleteFunc(jobs, func(j runner.Job) bool { return j.Status != listStatus })
			}
			machine, err := os.Hostname()
			if err != nil {
				return opts.fail("job", err.Error())
			}
			total := len(jobs)
			byteBounded := !listFull && !cmd.Flags().Changed("limit")
			jobs, truncatedMsg, err := applyListLimit(jobs, listLimit, listFull, "jobs")
			if err != nil {
				return opts.fail("job", err.Error())
			}
			if !filterByStatus {
				pollProblems, err = runner.SyncRemoteJobs(cmd.Context(), store, cfg, nil, jobs)
				if err != nil {
					return opts.fail("job", err.Error())
				}
			}
			if listJSON {
				type jobListEntry struct {
					ID                string `json:"id"`
					Status            string `json:"status"`
					Capability        string `json:"capability"`
					Namespace         string `json:"namespace,omitempty"`
					Cwd               string `json:"cwd,omitempty"`
					CheckStatus       string `json:"check,omitempty"`
					Host              string `json:"host,omitempty"`
					Account           string `json:"account,omitempty"`
					WaitReason        string `json:"reason,omitempty"`
					ExitCode          *int64 `json:"exit_code,omitempty"`
					Tier              string `json:"tier,omitempty"`
					ParentSessionID   string `json:"parent,omitempty"`
					SessionID         string `json:"session_id,omitempty"`
					Depth             int    `json:"depth,omitempty"`
					WarnDepthExceeded bool   `json:"warn_depth_exceeded,omitempty"`
					Result            string `json:"result,omitempty"`
					ResultTruncated   bool   `json:"result_truncated,omitempty"`
					ResultBytes       int    `json:"result_bytes,omitempty"`
					ResultPath        string `json:"result_path,omitempty"`
				}
				entries := make([]jobListEntry, 0, len(jobs))
				for _, j := range jobs {
					shown := jobListFields(j, byteBounded)
					sessionID, err := store.JobSessionID(cmd.Context(), j)
					if err != nil {
						return opts.fail(j.ID, err.Error())
					}
					entry := jobListEntry{
						ID:                j.ID,
						Status:            j.Status,
						Capability:        j.Capability,
						Namespace:         shown.namespace,
						Cwd:               shown.cwd,
						CheckStatus:       shown.check,
						Host:              cmp.Or(j.Host, machine),
						Account:           j.Account,
						Tier:              j.Tier,
						ParentSessionID:   j.ParentSessionID,
						SessionID:         sessionID,
						Depth:             j.Depth,
						WarnDepthExceeded: j.WarnDepthExceeded,
					}
					entry.WaitReason = j.PendingReason()
					if j.ExitCode.Valid {
						code := j.ExitCode.Int64
						entry.ExitCode = &code
					}
					if j.Result != "" {
						preview, truncated, resultPath, err := jobListResult(store.Path, j, listFull, byteBounded)
						if err != nil {
							return opts.fail(j.ID, err.Error())
						}
						if truncated {
							entry.Result = strings.Join(strings.Fields(preview), " ")
							entry.ResultTruncated = true
							entry.ResultBytes = len(j.Result)
							entry.ResultPath = resultPath
						} else {
							entry.Result = preview
							entry.ResultPath = resultPath
						}
					}
					entries = append(entries, entry)
				}
				if byteBounded {
					if entries, err = fitJSONRows(opts.errOut, entries, total, "jobs"); err != nil {
						return opts.fail("job", err.Error())
					}
				}
				return writeJSON(opts.out, entries)
			}
			r := opts.report(opts.out)
			var rowEnds []int
			for _, j := range jobs {
				msg, err := jobNoteMessage(cmd.Context(), store, j, machine, listFull, byteBounded)
				if err != nil {
					return opts.fail(j.ID, err.Error())
				}
				r.Note(j.ID, msg)
				warnDepthExceeded(r, j)
				rowEnds = append(rowEnds, len(r.Findings))
			}
			render := func(shown int, notice string) *runner.Report {
				out := opts.report(opts.out)
				if shown > 0 {
					out.Findings = append(out.Findings, r.Findings[:rowEnds[shown-1]]...)
				}
				for _, problem := range pollProblems {
					if byteBounded {
						problem, _ = runner.TruncateRunes(problem, runner.SessionSnippetPreviewRunes)
					}
					out.Warning("remote_poll", problem)
				}
				if notice != "" {
					out.Warning("truncated", notice)
				}
				return out
			}
			shown := len(jobs)
			if byteBounded {
				notice := func(n int) string {
					if n < total {
						return truncationMessage(n, total, "jobs")
					}
					return ""
				}
				shown, err = runner.FitRows(shown, func(n int) (bool, error) { return render(n, notice(n)).FitsDefaultOutput() })
				if err != nil {
					return opts.fail("job", err.Error())
				}
				truncatedMsg = notice(shown)
			}
			return render(shown, truncatedMsg).Flush()
		},
	}
	listCmd.Flags().IntVar(&listLimit, "limit", runner.DefaultListLimit, "maximum jobs to return (0 for unlimited)")
	listCmd.Flags().BoolVar(&listFull, "full", false, "return all jobs and full inline results without truncation")
	listCmd.Flags().BoolVar(&listJSON, "json", false, "emit jobs as a JSON array")
	listCmd.Flags().StringVar(&listStatus, "status", "", "list only jobs with this status: "+strings.Join(listStatuses, ", "))

	statusCmd := &cobra.Command{
		Use:   "status <id>",
		Short: "Show one job's status and details",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			id := args[0]
			cfg, _, store, err := opts.openEnv()
			if err != nil {
				return opts.fail(id, err.Error())
			}
			defer store.Close()
			_, _ = store.ReapExpiredLeases(cmd.Context())
			found, err := store.GetJob(cmd.Context(), id)
			if errors.Is(err, sql.ErrNoRows) {
				return opts.fail(id, "job not found")
			}
			if err != nil {
				return opts.fail(id, err.Error())
			}
			jobs := []runner.Job{found}
			pollProblems, err := runner.SyncRemoteJobs(cmd.Context(), store, cfg, nil, jobs)
			if err != nil {
				return opts.fail(id, err.Error())
			}
			machine, err := os.Hostname()
			if err != nil {
				return opts.fail(id, err.Error())
			}
			msg, err := jobNoteMessage(cmd.Context(), store, jobs[0], machine, false, false)
			if err != nil {
				return opts.fail(id, err.Error())
			}
			r := opts.report(opts.out)
			r.Note(id, msg)
			warnDepthExceeded(r, jobs[0])
			for _, problem := range pollProblems {
				r.Warning("remote_poll", problem)
			}
			return r.Flush()
		},
	}

	stopCmd := &cobra.Command{
		Use:   "stop <id>",
		Short: "Stop a job and its process group",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			id := args[0]
			cfg, _, store, err := opts.openEnv()
			if err != nil {
				return opts.fail(id, err.Error())
			}
			defer store.Close()
			j, err := runner.StopJobAnywhere(cmd.Context(), store, cfg, nil, id)
			if err != nil {
				return opts.fail(id, err.Error())
			}
			r := opts.report(opts.out)
			r.Note(j.ID, "status="+j.Status)
			return r.Flush()
		},
	}

	artifactCmd := &cobra.Command{
		Use:   "artifact <job id> <path>",
		Short: "Save a copy of a file or diff for blind review",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			jobID, srcPath := args[0], args[1]
			_, dbPath, store, err := opts.openEnv()
			if err != nil {
				return opts.fail(jobID, err.Error())
			}
			defer store.Close()
			if _, err := store.GetJob(cmd.Context(), jobID); err != nil {
				if errors.Is(err, sql.ErrNoRows) {
					return opts.fail(jobID, "job not found")
				}
				return opts.fail(jobID, err.Error())
			}
			name, err := runner.SaveJobArtifact(dbPath, jobID, srcPath)
			if err != nil {
				return opts.fail(jobID, err.Error())
			}
			r := opts.report(opts.out)
			r.Note(jobID, "artifact="+name)
			return r.Flush()
		},
	}

	var waitAny, waitFull bool
	var waitTimeout time.Duration
	waitCmd := &cobra.Command{
		Use:   "wait <id>...",
		Short: "Wait for jobs to end, printing each status and final answer as its job ends",
		Args:  cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, _, store, err := opts.openEnv()
			if err != nil {
				return opts.fail("job", err.Error())
			}
			defer store.Close()
			timeout := waitTimeout
			if !cmd.Flags().Changed("timeout") {
				if timeout, err = runner.DefaultWaitTimeout(cmd.Context(), store, cfg, os.LookupEnv); err != nil {
					return opts.fail("job", err.Error())
				}
			}
			if timeout < 0 {
				return opts.fail("job", fmt.Sprintf("invalid timeout %s: must not be negative", timeout))
			}
			wait := runner.JobWait{Store: store, Config: cfg, IDs: args, Any: waitAny, Timeout: timeout, Full: waitFull}
			wait.OnEnd = func(report string) error {
				_, err := fmt.Fprintln(opts.out, report)
				return err
			}
			summary, err := wait.Run(cmd.Context())
			if err != nil && !errors.Is(err, runner.ErrJobFailed) && !errors.Is(err, runner.ErrWaitTimedOut) && !errors.Is(err, runner.ErrJobUnreachable) {
				return opts.fail("job", err.Error())
			}
			if summary != "" {
				if _, writeErr := fmt.Fprintln(opts.out, summary); writeErr != nil {
					return writeErr
				}
			}
			if err != nil {
				return errReported
			}
			return nil
		},
	}
	waitCmd.Flags().BoolVar(&waitAny, "any", false, "return when any listed job ends instead of all")
	waitCmd.Flags().DurationVar(&waitTimeout, "timeout", 0, "longest time to wait, for example 90s (default: the caller's provider cache window minus 1 minute)")
	waitCmd.Flags().BoolVar(&waitFull, "full", false, "return full untruncated job results inline")

	runCmd := &cobra.Command{
		Use:    "run <id>",
		Short:  "Execute one queued job without a background service",
		Args:   cobra.ExactArgs(1),
		Hidden: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, dbPath, store, err := opts.openEnv()
			if err != nil {
				return opts.fail(args[0], err.Error())
			}
			defer store.Close()
			srv := &runner.Server{Store: store, Config: cfg, PollInterval: executorPollInterval}
			report := func(err error) { fmt.Fprintf(opts.errOut, "%s:0:0: error: %v\n", args[0], err) }
			if err := srv.RunQueuedJob(cmd.Context(), dbPath, args[0], report); err != nil {
				return opts.fail(args[0], err.Error())
			}
			return nil
		},
	}

	retryCmd := &cobra.Command{
		Use:   "retry <id>",
		Short: "Queue a failed job again as a new job",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, _, store, err := opts.openEnv()
			if err != nil {
				return opts.fail(args[0], err.Error())
			}
			defer store.Close()
			j, err := runner.RetryJob(cmd.Context(), store, cfg, nil, args[0])
			if err != nil {
				return opts.fail(args[0], err.Error())
			}
			_, err = fmt.Fprintln(opts.out, j.ID)
			return err
		},
	}

	jc.AddCommand(addCmd, listCmd, statusCmd, stopCmd, artifactCmd, waitCmd, runCmd, retryCmd)
	return jc
}

type jobListShownFields struct {
	namespace, cwd, check string
}

func jobListFields(job runner.Job, compact bool) jobListShownFields {
	fields := jobListShownFields{namespace: job.Namespace, cwd: job.Cwd, check: cmp.Or(job.CheckStatus, runner.JobCheckUnchecked)}
	if !compact {
		return fields
	}
	fields.cwd = runner.ShortenHome(fields.cwd)
	if fields.namespace == runner.DefaultNamespace {
		fields.namespace = ""
	}
	if fields.check == runner.JobCheckUnchecked {
		fields.check = ""
	}
	return fields
}

func jobNoteMessage(ctx context.Context, store *runner.Store, j runner.Job, machine string, full, compact bool) (string, error) {
	shown := jobListFields(j, compact)
	msg := fmt.Sprintf("status=%s capability=%s", j.Status, j.Capability)
	if shown.namespace != "" {
		msg += " namespace=" + shown.namespace
	}
	if shown.cwd != "" || !compact {
		msg += " cwd=" + shown.cwd
	}
	if shown.check != "" {
		msg += " check=" + shown.check
	}
	msg += " host=" + cmp.Or(j.Host, machine)
	if j.Account != "" {
		msg += " account=" + j.Account
	}
	if reason := j.PendingReason(); reason != "" {
		msg += fmt.Sprintf(" reason=%q", reason)
	}
	if j.ExitCode.Valid {
		msg += fmt.Sprintf(" exit_code=%d", j.ExitCode.Int64)
	}
	if j.Tier != "" {
		msg += " tier=" + j.Tier
	}
	if j.ParentSessionID != "" {
		msg += " parent=" + j.ParentSessionID
	}
	sessionID, err := store.JobSessionID(ctx, j)
	if err != nil {
		return "", err
	}
	if sessionID != "" {
		msg += " session_id=" + sessionID
	}
	if j.Result == "" {
		return msg, nil
	}
	preview, truncated, resultPath, err := jobListResult(store.Path, j, full, compact)
	if err != nil {
		return "", err
	}
	if truncated {
		msg += fmt.Sprintf(" result=%q result_truncated=true result_bytes=%d", strings.Join(strings.Fields(preview), " "), len(j.Result))
	} else {
		msg += fmt.Sprintf(" result=%q", preview)
	}
	if resultPath != "" {
		msg += " result_path=" + resultPath
	}
	return msg, nil
}

func warnDepthExceeded(r *runner.Report, j runner.Job) {
	if j.WarnDepthExceeded {
		r.Warning(j.ID, fmt.Sprintf("spawn depth %d exceeded warn_depth", j.Depth))
	}
}

func jobListResult(dbPath string, job runner.Job, full, compact bool) (preview string, truncated bool, path string, err error) {
	preview, truncated, path, err = runner.FormatJobResult(dbPath, job.ID, job.Result, full)
	if err != nil || !compact {
		return preview, truncated, path, err
	}
	if short, cut := runner.TruncateRunes(strings.Join(strings.Fields(preview), " "), runner.ListPreviewRunes); cut {
		preview, truncated = short, true
		if path == "" {
			path, err = runner.WriteJobResultFile(dbPath, job.ID, job.Result)
		}
	}
	return preview, truncated, runner.ShortenHome(path), err
}

func sessionLifecycleCmds(opts *appOpts) []*cobra.Command {
	var harness, id, jobID, family, supersededBy, permissionMode, peerSocket, kind string
	addCmd := &cobra.Command{
		Use:   "add <transcript>",
		Short: "Register or update a session transcript",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			transcriptPath := args[0]
			if !runner.ValidHarness(harness) {
				return opts.fail(id, fmt.Sprintf("unsupported harness %q", harness))
			}
			if id == "" {
				return opts.fail("sessions", "id is required")
			}
			_, _, store, err := opts.openEnv()
			if err != nil {
				return opts.fail(id, err.Error())
			}
			defer store.Close()

			host, _ := os.Hostname()
			sess := runner.Session{
				ID:             id,
				Namespace:      opts.namespace,
				Harness:        harness,
				Transcript:     transcriptPath,
				JobID:          jobID,
				Family:         family,
				SupersededBy:   supersededBy,
				PermissionMode: permissionMode,
				PeerSocket:     peerSocket,
				Kind:           kind,
				Host:           host,
			}
			if _, statErr := os.Stat(transcriptPath); statErr == nil {
				sum, parseErr := runner.ParseTranscript(harness, transcriptPath, time.Now(), 0, false)
				if parseErr != nil {
					return opts.fail(transcriptPath, parseErr.Error())
				}
				if !sum.StartedAt.IsZero() {
					sess.StartedAt = sum.StartedAt.Unix()
				}
				if !sum.LastEntryAt.IsZero() {
					sess.LastEntryAt = sum.LastEntryAt.Unix()
				}
				sess.LastAction = sum.LastAction
				sess.LastEntryCount = sum.EntryCount
				sess.State = sum.State
			}
			if err := store.UpsertSession(cmd.Context(), sess); err != nil {
				return opts.fail(id, err.Error())
			}
			r := opts.report(opts.out)
			r.Note(id, fmt.Sprintf("harness=%s namespace=%s host=%s started_at=%d", sess.Harness, sess.Namespace, sess.Host, sess.StartedAt))
			return r.Flush()
		},
	}
	addCmd.Flags().StringVar(&harness, "harness", "", "harness (claude, codex, agy)")
	addCmd.Flags().StringVar(&id, "id", "", "conversation id")
	addCmd.Flags().StringVar(&jobID, "job", "", "associated job id")
	addCmd.Flags().StringVar(&family, "family", "", "session family")
	addCmd.Flags().StringVar(&supersededBy, "superseded-by", "", "active continuation session uuid")
	addCmd.Flags().StringVar(&permissionMode, "permission-mode", "", "permission mode (standard, auto, bypassPermissions)")
	addCmd.Flags().StringVar(&peerSocket, "peer-socket", "", "live peer socket path")
	addCmd.Flags().StringVar(&kind, "kind", "", "session kind (worker, interactive, loop, review, base)")
	_ = addCmd.MarkFlagRequired("harness")
	_ = addCmd.MarkFlagRequired("id")

	stopCmd := &cobra.Command{
		Use:   "stop <session>",
		Short: "Stop a started worker session and its process group",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			sessID := args[0]
			_, _, store, err := opts.openEnv()
			if err != nil {
				return opts.fail(sessID, err.Error())
			}
			defer store.Close()
			if sessID, err = store.ResolveAlias(cmd.Context(), sessID); err != nil {
				return opts.fail(args[0], err.Error())
			}
			sess, err := store.GetSession(cmd.Context(), sessID)
			if err != nil {
				if errors.Is(err, sql.ErrNoRows) {
					return opts.fail(sessID, runner.MissingSessionMessage(sessID, "session not found"))
				}
				return opts.fail(sessID, err.Error())
			}
			if sess.PID.Valid || sess.PGID.Valid {
				pid := int(sess.PID.Int64)
				pgid := int(sess.PGID.Int64)
				if pgid <= 0 {
					pgid = pid
				}
				if _, err := runner.KillProcessGroup(pgid, pid, sess.ProcStartTime); err != nil {
					return opts.fail(sessID, err.Error())
				}
			}
			if err := store.MarkSessionExited(cmd.Context(), sessID); err != nil {
				return opts.fail(sessID, err.Error())
			}
			r := opts.report(opts.out)
			r.Note(sessID, "stopped")
			return r.Flush()
		},
	}

	checkedCmd := &cobra.Command{
		Use:   "checked <session> <result>",
		Short: "Mark a session check outcome",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			sessID, outcome := args[0], args[1]
			if outcome != "pass" {
				return opts.fail(sessID, fmt.Sprintf("unsupported outcome %q (want pass)", outcome))
			}
			_, _, store, err := opts.openEnv()
			if err != nil {
				return opts.fail(sessID, err.Error())
			}
			defer store.Close()
			if sessID, err = store.ResolveAlias(cmd.Context(), sessID); err != nil {
				return opts.fail(args[0], err.Error())
			}
			sess, err := store.GetSession(cmd.Context(), sessID)
			if err != nil {
				return opts.fail(sessID, runner.MissingSessionMessage(sessID, err.Error()))
			}
			clearedCount := sess.LastEntryCount
			clearedAt := sess.LastEntryAt
			if sess.Transcript != "" {
				if sum, parseErr := runner.ParseTranscript(sess.Harness, sess.Transcript, time.Now(), 0, false); parseErr == nil {
					clearedCount = sum.EntryCount
					if !sum.LastEntryAt.IsZero() {
						clearedAt = sum.LastEntryAt.Unix()
					}
				}
			}
			if err := store.ClearSessionStuck(cmd.Context(), sessID, clearedCount, clearedAt); err != nil {
				return opts.fail(sessID, err.Error())
			}
			r := opts.report(opts.out)
			r.Note(sessID, "stuck cleared")
			return r.Flush()
		},
	}

	var message, resumeModel, resumeEffort, resumeMode string
	var printOnly, resumeForce bool
	resumeCmd := &cobra.Command{
		Use:   "resume <session>",
		Short: "Resume a session",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			sessID := args[0]
			cfg, _, store, err := opts.openEnv()
			if err != nil {
				return opts.fail(sessID, err.Error())
			}
			if sessID, err = store.ResolveAlias(cmd.Context(), sessID); err != nil {
				_ = store.Close()
				return opts.fail(args[0], err.Error())
			}
			sess, err := store.GetSession(cmd.Context(), sessID)
			var aliases []string
			if err == nil {
				aliases, err = store.SessionAliasNames(cmd.Context(), sessID)
			}
			defer func() { _ = store.Close() }()
			if err != nil {
				if errors.Is(err, sql.ErrNoRows) {
					return opts.fail(sessID, runner.MissingSessionMessage(sessID, "session not found"))
				}
				return opts.fail(sessID, err.Error())
			}
			switch {
			case resumeModel != "":
				sess.Model = resumeModel
			case message == "" && sess.Harness == runner.HarnessAgy:
				sess.Model = ""
			}
			hc, err := runner.BuildResumeCommand(cfg, sess, message, resumeEffort)
			if err != nil {
				return opts.fail(sessID, err.Error())
			}
			if message == "" && sess.Kind != runner.KindWorker {
				if hc, err = runner.ResumeInMode(hc, sess.Harness, resumeMode); err != nil {
					return opts.fail(sessID, err.Error())
				}
			}
			var alias string
			if slices.Contains(aliases, args[0]) {
				alias = args[0]
			} else if len(aliases) > 0 {
				alias = aliases[0]
			}
			if gone, lastAt := runner.SessionCacheGone(sess, time.Now()); gone && !resumeForce {
				var live bool
				if message == "" {
					if live, err = runner.SessionLive(cmd.Context(), store, nil, cfg, sess, hc); err != nil {
						return opts.fail(sessID, err.Error())
					}
				}
				if !live {
					return opts.fail(sessID, fmt.Sprintf("session cache expired (last entry %s, over %d minutes ago); resuming will send the whole history again without the prompt cache, to resume anyway run: rel sessions resume %s --force", lastAt.UTC().Format(time.RFC3339), runner.DefaultCacheTTLMinutes, args[0]))
				}
				hc = runner.RefuseRestart(hc)
			}
			if message == "" {
				if hc, err = runner.ResumeOnOwningHost(cmd.Context(), store, nil, cfg, sess, hc); err != nil {
					return opts.fail(sessID, err.Error())
				}
			}
			_ = store.Close()
			shown := hc.Format()
			if !printOnly {
				shown = cmp.Or(hc.Shown, shown)
			}
			if _, err := fmt.Fprintln(opts.out, shown); err != nil {
				return err
			}
			if printOnly {
				return nil
			}
			if _, _, store, openErr := opts.openEnv(); openErr == nil {
				_ = store.IncrementSessionWakeup(cmd.Context(), sessID)
				_ = store.Close()
			}
			connect := func() error {
				if message == "" {
					var remoteHost string
					if hc.Args[0] == runner.SSHProgram {
						remoteHost = sess.Host
					}
					if err := writeTerminalTitle(opts.out, alias, hc.Session, sess.Harness, remoteHost); err != nil {
						return err
					}
				}
				execCmd := exec.CommandContext(cmd.Context(), hc.Args[0], hc.Args[1:]...)
				execCmd.Env = append(execCmd.Environ(), hc.Env...)
				if err := hc.PrepareLeanAgent(execCmd.Environ()); err != nil {
					return err
				}
				execCmd.Stdin = os.Stdin
				execCmd.Stdout = opts.out
				execCmd.Stderr = opts.errOut
				return execCmd.Run()
			}
			if message == "" && hc.Args[0] == runner.SSHProgram {
				err = reconnectOnDrop(cmd.Context(), opts.pauseBeforeReconnect(sessID), connect)
			} else {
				err = connect()
			}
			if err != nil {
				return opts.fail(sessID, err.Error())
			}
			return nil
		},
	}
	resumeCmd.Flags().StringVar(&message, "message", "", "next prompt")
	resumeCmd.Flags().StringVar(&resumeMode, "mode", runner.RoleOrchestrator, "orchestrator (delegate through relajo_spawn) or direct (no tool is blocked), for an interactive resume")
	resumeCmd.MarkFlagsMutuallyExclusive("mode", "message")
	resumeCmd.Flags().BoolVar(&printOnly, "print", false, "print command without running")
	resumeCmd.Flags().BoolVar(&resumeForce, "force", false, "resume even if the session prompt cache expired")
	resumeCmd.Flags().StringVar(&resumeModel, "model", "", "model name (default: the session model, but an interactive agy resume passes none; with --message, else the [tiers.cheap] model, else the harness CLI default)")
	resumeCmd.Flags().StringVar(&resumeEffort, "effort", "", "reasoning effort (low, medium, high)")

	var startModel, startEffort, startPermMode, startCwd, startCapability, startHost, startTier string
	var startBackground bool
	var startAlias, startProfile string
	var startMCP, startReuse bool
	var startPrint, startBypass, startDangerSandbox, startDangerSkip bool
	startCmd := &cobra.Command{
		Use:   "start <claude|codex|agy> -- <prompt>",
		Short: "Start a new session",
		Args:  requirePromptOrPointToOpen,
		RunE: func(cmd *cobra.Command, args []string) error {
			h := args[0]
			prompt := strings.Join(args[1:], " ")
			cfg, err := runner.LoadConfig("")
			if err != nil {
				return opts.fail(h, err.Error())
			}
			if err := runner.CheckBypassEnv(cfg.Path); err != nil {
				return opts.fail(h, err.Error())
			}
			if startBypass || startDangerSandbox || startDangerSkip || startPermMode == "bypassPermissions" {
				return opts.fail(h, fmt.Sprintf("bypass flag refused; set allow_bypass = true in %s", cfg.Path))
			}
			for _, a := range args[1:] {
				if runner.IsBypassArg(a) {
					return opts.fail(h, fmt.Sprintf("bypass argument %q refused; set allow_bypass = true in %s", a, cfg.Path))
				}
			}
			if !runner.ValidHarness(h) {
				return opts.fail(h, fmt.Sprintf("unsupported harness %q", h))
			}
			if startAlias != "" {
				if err := runner.ValidateAliasName(startAlias); err != nil {
					return opts.fail(h, err.Error())
				}
			}
			if startReuse && startAlias == "" {
				return opts.fail(h, "--reuse needs --alias")
			}
			var startOptions []runner.StartOption
			if startProfile != "" {
				profile, err := cfg.LookupProfile(startProfile, h, startMCP)
				if err != nil {
					return opts.fail(h, err.Error())
				}
				startOptions = append(startOptions, runner.WithProfile(profile))
			}
			var tier runner.Tier
			if startTier != "" {
				if tier, err = cfg.LookupTier(startTier); err != nil {
					return opts.fail(h, err.Error())
				}
				switch {
				case tier.IsPool():
					if len(tier.Matching(h, startModel)) == 0 {
						return opts.fail(h, fmt.Sprintf("tier %q has no candidate with harness %q and model %q", startTier, h, cmp.Or(startModel, "any")))
					}
				case tier.Harness != h:
					return opts.fail(h, fmt.Sprintf("tier %q uses harness %q, not %q", startTier, tier.Harness, h))
				default:
					startModel = cmp.Or(startModel, tier.Model)
					startEffort = cmp.Or(startEffort, tier.Effort)
				}
			}
			if _, err := runner.ValidateEffort(startEffort); err != nil {
				return opts.fail(h, err.Error())
			}
			reuseRequested := startReuse || startAlias != "" && tier.IsPool()
			workDir := startCwd
			capability := cmp.Or(startCapability, tier.Capability)
			var spawner runner.Spawner
			var route runner.Route
			routed := startBackground || capability != "" || startHost != "" || tier.IsPool()
			pool := runner.PoolRequest{Tier: tier, Harness: h, Model: startModel, Capability: startCapability, Host: startHost, Preview: startPrint}
			if reuseRequested {
				pool.Alias = startAlias
			}
			var pooled runner.PoolRoute
			if routed && (!startPrint || tier.IsPool()) {
				_, dbPath, store, openErr := opts.openEnv()
				if openErr != nil {
					return opts.fail(h, openErr.Error())
				}
				defer store.Close()
				parent, err := runner.CallerSessionFromEnv(cmd.Context(), store, os.LookupEnv)
				if err != nil {
					return opts.fail(h, err.Error())
				}
				spawner = runner.Spawner{Store: store, Config: cfg, DBPath: dbPath, Namespace: opts.namespace, ParentSessionID: parent}
				if tier.IsPool() {
					if pooled, err = spawner.RoutePool(cmd.Context(), pool); err != nil {
						return opts.fail(h, err.Error())
					}
					route = pooled.Route
				} else if route, err = spawner.Route(cmd.Context(), capability, startHost); err != nil {
					return opts.fail(h, err.Error())
				}
			}
			if workDir != "" && !route.Remote {
				if workDir, err = runner.ResolveWorkDir(workDir); err != nil {
					return opts.fail(h, err.Error())
				}
			}
			if (startBackground || route.Remote) && !startPrint {
				request := runner.SpawnRequest{
					Task:    prompt,
					Harness: h,
					Model:   startModel,
					Effort:  startEffort,
					Tier:    startTier,
					Cwd:     workDir,
					Route:   route,
					Alias:   startAlias,
					MCP:     startMCP,
					Profile: startProfile,
					Reuse:   reuseRequested,
				}
				if tier.IsPool() {
					request = pooled.SpawnRequest(pool, request)
				}
				result, err := spawner.Spawn(cmd.Context(), request)
				if err != nil {
					return opts.fail(h, err.Error())
				}
				_, err = fmt.Fprintln(opts.out, result.Text())
				return err
			}
			launch := runner.LaunchSelection{Model: startModel}
			namedModel := startModel
			if tier.IsPool() {
				if !pooled.Decision.Selected {
					return opts.fail(h, pooled.WaitReason)
				}
				launch = runner.AccountLaunch(cfg, pooled.Candidate.Model, pooled.Decision.Account)
				namedModel = pooled.Candidate.Model
				startEffort = cmp.Or(startEffort, pooled.Candidate.Effort)
			} else if startModel == "" {
				launch, err = opts.selectLaunch(cmd.Context(), h, runner.TierCheap)
				if err != nil {
					return opts.fail(h, err.Error())
				}
			}
			if startMCP {
				option, err := opts.relajoMCPOption(cfg)
				if err != nil {
					return opts.fail(h, err.Error())
				}
				startOptions = append(startOptions, option)
			}
			var reuse *runner.Reuse
			harnessPrompt := prompt
			if reuseRequested {
				dir := workDir
				if dir == "" {
					if dir, err = os.Getwd(); err != nil {
						return opts.fail(h, err.Error())
					}
				}
				_, _, store, openErr := opts.openEnv()
				if openErr != nil {
					return opts.fail(h, openErr.Error())
				}
				decided, err := store.DecideReuse(cmd.Context(), cfg, runner.ReuseRequest{
					Alias:      startAlias,
					Harness:    h,
					Model:      namedModel,
					Cwd:        dir,
					ConfigHome: runner.ConfigHome(h, slices.Concat(os.Environ(), launch.Env)),
					Task:       prompt,
					Preview:    startPrint,
				})
				if err := errors.Join(err, store.Close()); err != nil {
					return opts.fail(h, err.Error())
				}
				reuse, harnessPrompt = &decided, decided.Prompt
				if decided.ResumeID != "" {
					launch.Model = cmp.Or(namedModel, decided.Previous.Model, launch.Model)
					startOptions = append(startOptions, runner.WithResume(decided.ResumeID))
				}
			}
			hc, err := runner.BuildStartCommand(h, launch.Model, startEffort, harnessPrompt, "", cfg, startOptions...)
			if err != nil {
				return opts.fail(h, err.Error())
			}
			hc.Env = append(hc.Env, launch.Env...)
			if startPrint {
				for _, w := range hc.Warnings {
					fmt.Fprintf(opts.errOut, "%s:0:0: warning: %s\n", h, w)
				}
				for _, n := range hc.Notes {
					fmt.Fprintf(opts.errOut, "%s:0:0: note: %s\n", h, n)
				}
				_, err := fmt.Fprintln(opts.out, hc.Format())
				return err
			}

			accountEnv, err := runner.AccountEnv(cmd.Context(), cfg, launch.Account)
			if err != nil {
				return opts.fail(h, err.Error())
			}

			r := opts.report(opts.errOut)
			for _, w := range hc.Warnings {
				r.Warning(h, w)
			}
			for _, n := range hc.Notes {
				r.Note(h, n)
			}
			jobID, insideJob := os.LookupEnv(runner.JobEnvKey)
			if !insideJob && len(r.Findings) > 0 {
				_ = r.Flush()
			}

			cwd := workDir
			if cwd == "" {
				if cwd, err = os.Getwd(); err != nil {
					return opts.fail(h, err.Error())
				}
			}
			if h == runner.HarnessClaude {
				if err := runner.InstallClaudeHooks(cwd, "", opts.dbPath); err != nil {
					return opts.fail(h, err.Error())
				}
			}
			host, _ := os.Hostname()
			parentID, _ := os.LookupEnv("RELAJO_SESSION")
			startedAt := time.Now().Unix()
			recordedID := hc.Session

			registerSession := func(ctx context.Context, id string, pid, pgid int, procStart string) {
				_, _, store, openErr := opts.openEnv()
				if openErr != nil {
					return
				}
				defer store.Close()
				depth := 0
				if parentID != "" {
					if parent, perr := store.GetSession(ctx, parentID); perr == nil {
						depth = parent.Depth + 1
					} else {
						depth = 1
					}
				}
				sess := runner.Session{
					ID:              id,
					Namespace:       opts.namespace,
					Harness:         h,
					JobID:           jobID,
					Transcript:      runner.FindTranscript(h, id),
					Model:           launch.Model,
					ParentSessionID: parentID,
					Depth:           depth,
					Host:            host,
					StartedAt:       startedAt,
					StartedByRel:    true,
					Cwd:             cwd,
					FirstPrompt:     prompt,
					ProcStartTime:   procStart,
					Kind:            runner.KindWorker,
					RelajoMCP:       startMCP,
					RuntimeState:    runner.RuntimeStarting,
					LastActivityAt:  startedAt,
				}
				if pid > 0 {
					sess.PID = sql.NullInt64{Int64: int64(pid), Valid: true}
					sess.PGID = sql.NullInt64{Int64: int64(pgid), Valid: true}
				}
				_ = store.UpsertSession(ctx, sess)
			}

			harnessCtx, stopForwarding := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
			defer stopForwarding()
			execCmd := exec.CommandContext(harnessCtx, hc.Args[0], hc.Args[1:]...)
			execCmd.Env = slices.Concat(os.Environ(), accountEnv, hc.Env)
			execCmd.Dir = cwd
			if err := hc.PrepareLeanAgent(execCmd.Environ()); err != nil {
				return opts.fail(h, err.Error())
			}
			execCmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
			execCmd.Cancel = func() error { return syscall.Kill(-execCmd.Process.Pid, syscall.SIGKILL) }
			execCmd.Stdin = os.Stdin
			execCmd.Stderr = opts.errOut

			var stdoutPipe io.ReadCloser
			if h == runner.HarnessClaude || h == runner.HarnessCodex || h == runner.HarnessAgy {
				stdoutPipe, err = execCmd.StdoutPipe()
				if err != nil {
					return opts.fail(h, err.Error())
				}
			} else {
				execCmd.Stdout = opts.out
			}

			claudeAccount := ""
			if h == runner.HarnessClaude {
				claudeAccount = launch.Account
				if claudeAccount == "" {
					claudeAccount = os.Getenv("RELAJO_ACCOUNT")
				}
				if claudeAccount == "" {
					if accts := runner.OrderedAccounts(cfg, runner.HarnessClaude); len(accts) > 0 {
						claudeAccount = accts[0].Name
					}
				}
			}

			var aliasErr error
			nameSession := func(id string) {
				if startAlias == "" {
					return
				}
				_, _, store, openErr := opts.openEnv()
				if openErr != nil {
					aliasErr = openErr
					return
				}
				aliasErr = errors.Join(store.SetAlias(cmd.Context(), startAlias, id), store.Close())
			}

			if recordedID != "" {
				registerSession(cmd.Context(), recordedID, 0, 0, "")
			}

			if err := execCmd.Start(); err != nil {
				if recordedID != "" {
					if _, _, store, openErr := opts.openEnv(); openErr == nil {
						_ = store.MarkSessionExited(cmd.Context(), recordedID)
						_ = store.Close()
					}
				}
				return opts.fail(h, err.Error())
			}

			pid := execCmd.Process.Pid
			pgid := pid
			procStart, _ := runner.ProcessStartTime(pid)

			if recordedID != "" {
				if _, _, store, openErr := opts.openEnv(); openErr == nil {
					_ = store.RecordSessionProcess(cmd.Context(), recordedID, pid, pgid, procStart)
					_ = store.Close()
				}
				nameSession(recordedID)
			}

			var used runner.TokenUsage
			if stdoutPipe != nil {
				scanner := bufio.NewScanner(stdoutPipe)
				scanner.Buffer(make([]byte, 0, 64*1024), 10*1024*1024)
				for scanner.Scan() {
					line := scanner.Text()
					_, _ = fmt.Fprintln(opts.out, line)
					if h == runner.HarnessClaude && claudeAccount != "" {
						if readings, ok := runner.ParseClaudeRateLimitEvent(claudeAccount, line, time.Now()); ok {
							if _, _, store, openErr := opts.openEnv(); openErr == nil {
								for _, rd := range readings {
									_ = store.RecordUsageReading(cmd.Context(), rd)
								}
								_ = store.Close()
							}
						}
					}
					if recordedID != "" {
						if usage, ok := runner.ParseHarnessUsageLine(h, line); ok {
							used.CacheReadTokens = cmp.Or(usage.CacheReadTokens, used.CacheReadTokens)
							used.CacheWriteTokens = cmp.Or(usage.CacheWriteTokens, used.CacheWriteTokens)
							if _, _, store, openErr := opts.openEnv(); openErr == nil {
								_ = store.RecordSessionUsage(cmd.Context(), recordedID, usage)
								_ = store.Close()
							}
						}
					}
					if recordedID == "" {
						var foundID string
						if h == runner.HarnessCodex {
							foundID = runner.ExtractCodexThreadID(line)
						} else if h == runner.HarnessAgy {
							foundID = runner.ExtractAgyConversationID(line)
						}
						if foundID != "" {
							recordedID = foundID
							registerSession(cmd.Context(), recordedID, pid, pgid, procStart)
							nameSession(recordedID)
						}
					}
				}
			}

			runErr := execCmd.Wait()
			if recordedID != "" {
				if _, dbPath, store, openErr := opts.openEnv(); openErr == nil {
					if found := runner.FindTranscript(h, recordedID); found != "" {
						_ = store.UpdateSessionTranscript(cmd.Context(), recordedID, found)
					}
					_ = store.MarkSessionExited(cmd.Context(), recordedID)
					_ = store.Close()
					_ = runner.SpawnBackgroundSummarize("", dbPath, recordedID, "exit")
				}
			}
			if reuse != nil {
				report, err := reuse.Report(recordedID, used)
				if err != nil {
					return opts.fail(h, err.Error())
				}
				if _, err := fmt.Fprintln(opts.out, report); err != nil {
					return opts.fail(h, err.Error())
				}
			}
			if startAlias != "" && recordedID == "" {
				aliasErr = fmt.Errorf("alias %q not assigned: %s reported no session id", startAlias, h)
			}
			if err := errors.Join(runErr, aliasErr); err != nil {
				_ = opts.fail(h, err.Error())
				var exitErr *exec.ExitError
				if errors.As(runErr, &exitErr) && exitErr.ExitCode() != 0 {
					return exitCodeError{code: exitErr.ExitCode()}
				}
				return errReported
			}
			return nil
		},
	}
	startCmd.Flags().StringVar(&startModel, "model", "", "model name (default: the [tiers.cheap] model)")
	startCmd.Flags().StringVar(&startEffort, "effort", "", "reasoning effort (low, medium, high)")
	startCmd.Flags().BoolVar(&startPrint, "print", false, "print command without running")
	startCmd.Flags().BoolVar(&startMCP, "mcp", false, "load the Relajo MCP server in the worker")
	startCmd.Flags().StringVar(&startProfile, "profile", "", "[profiles.<name>] scoping a claude worker's prompt, tools, skills and settings")
	startCmd.Flags().BoolVar(&startBypass, "bypass", false, "refused; use allow_bypass in config.toml")
	startCmd.Flags().BoolVar(&startDangerSandbox, "dangerously-bypass-approvals-and-sandbox", false, "refused; use allow_bypass in config.toml")
	startCmd.Flags().BoolVar(&startDangerSkip, "dangerously-skip-permissions", false, "refused; use allow_bypass in config.toml")
	startCmd.Flags().StringVar(&startPermMode, "permission-mode", "", "refused when bypassPermissions")
	startCmd.Flags().StringVar(&startCwd, "cwd", "", "working directory for the session")
	startCmd.Flags().StringVar(&startCapability, "capability", "", "capability the session needs")
	startCmd.Flags().StringVar(&startHost, "host", "", "configured host to run on")
	startCmd.Flags().StringVar(&startTier, "tier", "", "tier supplying model, effort and capability")
	startCmd.Flags().StringVar(&startAlias, "alias", "", "name the session with this alias; a name in use moves to it")
	startCmd.Flags().BoolVar(&startReuse, "reuse", false, "resume the --alias session while its cache is warm, else start fresh with its summary (implied by a pool --tier)")
	startCmd.Flags().BoolVar(&startBackground, "background", false, "queue as a detached job and print its id")

	baseCmd := &cobra.Command{
		Use:   "base <session>",
		Short: "Mark a session as a prepared base after a successful file read",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			sessID := args[0]
			_, _, store, err := opts.openEnv()
			if err != nil {
				return opts.fail(sessID, err.Error())
			}
			defer store.Close()
			if sessID, err = store.ResolveAlias(cmd.Context(), sessID); err != nil {
				return opts.fail(args[0], err.Error())
			}
			sess, err := store.GetSession(cmd.Context(), sessID)
			if err != nil {
				if errors.Is(err, sql.ErrNoRows) {
					return opts.fail(sessID, runner.MissingSessionMessage(sessID, "session not found"))
				}
				return opts.fail(sessID, err.Error())
			}
			transcript := sess.Transcript
			if transcript == "" {
				transcript = runner.FindTranscript(sess.Harness, sess.ID)
			}
			if transcript == "" {
				return opts.fail(sessID, "session has no transcript")
			}
			sum, err := runner.ParseTranscript(sess.Harness, transcript, time.Now(), 0, false)
			if err != nil {
				return opts.fail(transcript, err.Error())
			}
			if !sum.HasSuccessfulFileRead {
				return opts.fail(sessID, "session transcript has no successful file read")
			}
			if err := store.MarkSessionBase(cmd.Context(), sessID); err != nil {
				return opts.fail(sessID, err.Error())
			}
			r := opts.report(opts.out)
			r.Note(sessID, "base=true")
			return r.Flush()
		},
	}

	var forkPrint bool
	forkCmd := &cobra.Command{
		Use:   "fork <session>",
		Short: "Fork a session marked as a base",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			sessID := args[0]
			_, _, store, err := opts.openEnv()
			if err != nil {
				return opts.fail(sessID, err.Error())
			}
			if sessID, err = store.ResolveAlias(cmd.Context(), sessID); err != nil {
				_ = store.Close()
				return opts.fail(args[0], err.Error())
			}
			sess, err := store.GetSession(cmd.Context(), sessID)
			if err != nil {
				_ = store.Close()
				if errors.Is(err, sql.ErrNoRows) {
					return opts.fail(sessID, runner.MissingSessionMessage(sessID, "session not found"))
				}
				return opts.fail(sessID, err.Error())
			}
			if !sess.IsBase {
				_ = store.Close()
				return opts.fail(sessID, "session is not a base; run rel sessions base first")
			}
			hc, err := runner.BuildForkCommand(sess.Harness, sess.ID, "")
			if err != nil {
				_ = store.Close()
				return opts.fail(sessID, err.Error())
			}
			if _, err := fmt.Fprintln(opts.out, hc.Format()); err != nil {
				_ = store.Close()
				return err
			}
			if forkPrint {
				return store.Close()
			}
			if hc.Session != "" {
				host, _ := os.Hostname()
				forked := runner.Session{
					ID:           hc.Session,
					Namespace:    sess.Namespace,
					Harness:      sess.Harness,
					JobID:        sess.JobID,
					Family:       sess.Family,
					Host:         host,
					StartedAt:    time.Now().Unix(),
					StartedByRel: true,
					ForkedFrom:   sess.ID,
				}
				if err := store.UpsertSession(cmd.Context(), forked); err != nil {
					_ = store.Close()
					return opts.fail(sessID, err.Error())
				}
			}
			_ = store.Close()
			execCmd := exec.CommandContext(cmd.Context(), hc.Args[0], hc.Args[1:]...)
			execCmd.Stdin = os.Stdin
			execCmd.Stdout = opts.out
			execCmd.Stderr = opts.errOut
			if err := execCmd.Run(); err != nil {
				return opts.fail(sessID, err.Error())
			}
			return nil
		},
	}
	forkCmd.Flags().BoolVar(&forkPrint, "print", false, "print command without running")

	return []*cobra.Command{addCmd, stopCmd, checkedCmd, resumeCmd, startCmd, baseCmd, forkCmd}
}

func checkCmd(opts *appOpts) *cobra.Command {
	return &cobra.Command{
		Use:   "check <session>",
		Short: "Inspect session transcript state",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			sessID := args[0]
			cfg, _, store, err := opts.openEnv()
			if err != nil {
				return opts.fail(sessID, err.Error())
			}
			defer store.Close()
			sess, err := runner.FindSession(cmd.Context(), store, cfg, nil, sessID)
			if err != nil {
				if errors.Is(err, sql.ErrNoRows) {
					return opts.fail(sessID, runner.MissingSessionMessage(sessID, "session not found"))
				}
				return opts.fail(sessID, err.Error())
			}
			sessID = sess.ID
			remoteArgs := []string{"check", sessID}
			if opts.jsonl {
				remoteArgs = append([]string{"--jsonl"}, remoteArgs...)
			}
			if handled, err := opts.inspectOnOwningHost(cmd.Context(), store, cfg, sess, remoteArgs); handled {
				return err
			}
			if sess.Transcript == "" {
				sess.Transcript = runner.ViewSession(cmd.Context(), store, sess, time.Now()).Transcript
			}
			if sess.Transcript == "" {
				return opts.fail(sessID, "session has no transcript")
			}
			sum, err := runner.ParseTranscript(
				sess.Harness,
				sess.Transcript,
				time.Now(),
				sess.StuckClearedCount,
				sess.State == runner.StateStuck,
			)
			if err != nil {
				return opts.fail(sess.Transcript, err.Error())
			}
			lastEntryUnix := int64(0)
			lastActionStr := ""
			if !sum.LastEntryAt.IsZero() {
				lastEntryUnix = sum.LastEntryAt.Unix()
			}
			if !sum.LastActionAt.IsZero() {
				lastActionStr = sum.LastActionAt.UTC().Format(time.RFC3339)
			}
			if err := store.UpdateSessionCheck(cmd.Context(), sessID, sum.LastAction, sum.State, lastEntryUnix, sum.EntryCount); err != nil {
				return opts.fail(sessID, err.Error())
			}
			r := opts.report(opts.out)
			msg := fmt.Sprintf("state=%s last_action=%s time=%s", sum.State, sum.LastAction, lastActionStr)
			if sum.StuckReason != "" {
				msg += " reason=" + sum.StuckReason
			}
			alias, err := store.AliasField(cmd.Context(), "alias", sessID)
			if err != nil {
				return opts.fail(sessID, err.Error())
			}
			msg += alias
			if summary := runner.ActivitySummary(cmd.Context(), sess, sess.Transcript); summary != "" {
				msg += fmt.Sprintf(" summary=%q", summary)
			}
			if sum.State == runner.StateStuck {
				r.Warning(sessID, msg)
			} else {
				r.Note(sessID, msg)
			}
			return r.Flush()
		},
	}
}

func serveCmd(opts *appOpts) *cobra.Command {
	var leaseStr, pollStr string
	var hangTimeout time.Duration
	cmd := &cobra.Command{
		Use:   "serve",
		Short: "Run the rel job and wake daemon",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) (err error) {
			lease, err := time.ParseDuration(leaseStr)
			if err != nil || lease <= 0 {
				return opts.fail("serve", fmt.Sprintf("invalid lease duration %q", leaseStr))
			}
			poll, err := time.ParseDuration(pollStr)
			if err != nil || poll <= 0 {
				return opts.fail("serve", fmt.Sprintf("invalid poll duration %q", pollStr))
			}
			if hangTimeout <= 0 {
				return opts.fail("serve", fmt.Sprintf("invalid hang timeout %s: must be positive", hangTimeout))
			}
			cfg, dbPath, store, err := opts.openEnv()
			if err != nil {
				return opts.fail("serve", err.Error())
			}
			defer store.Close()

			ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
			defer stop()

			release, err := runner.HoldServeLock(dbPath)
			if err != nil {
				return opts.fail("serve", err.Error())
			}
			defer func() { err = errors.Join(err, release()) }()
			defer func() {
				closeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), sshCloseTimeout)
				defer cancel()
				err = errors.Join(err, runner.CloseSSHConnections(closeCtx, cfg))
			}()

			srv := &runner.Server{
				Store:         store,
				Config:        cfg,
				LeaseDuration: lease,
				PollInterval:  poll,
				HangTimeout:   hangTimeout,
				Logger:        log.New(opts.errOut, "rel serve: ", log.LstdFlags),
			}
			if err := srv.Run(ctx); err != nil {
				return opts.fail("serve", err.Error())
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&leaseStr, "lease", "60s", "job lease duration")
	cmd.Flags().StringVar(&pollStr, "poll", "100ms", "scheduler poll interval")
	cmd.Flags().DurationVar(&hangTimeout, "hang-timeout", runner.DefaultHangTimeout, "terminate a running job that writes no output for this long")
	return cmd
}

func mcpCmd(opts *appOpts) *cobra.Command {
	var toolTimeout time.Duration
	cmd := &cobra.Command{
		Use:   "mcp",
		Short: "Run stdio MCP server exposing relajo_spawn, relajo_status, relajo_stop, relajo_message, relajo_sessions, relajo_fleet and relajo_alias",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if toolTimeout < 0 {
				return opts.fail("mcp", fmt.Sprintf("invalid tool timeout %s: must not be negative", toolTimeout))
			}
			cfg, dbPath, store, err := opts.openEnv()
			if err != nil {
				return opts.fail("mcp", err.Error())
			}
			defer store.Close()

			srv := &runner.MCPServer{
				Store:       store,
				Config:      cfg,
				DBPath:      dbPath,
				Namespace:   opts.namespace,
				Version:     version,
				ToolTimeout: toolTimeout,
			}
			if err := srv.Serve(cmd.Context(), os.Stdin, opts.out); err != nil {
				return opts.fail("mcp", err.Error())
			}
			return nil
		},
	}
	cmd.Flags().DurationVar(&toolTimeout, "tool-timeout", runner.DefaultToolTimeout, "maximum duration for a single tool call")
	return cmd
}

func hookCmd(opts *appOpts) *cobra.Command {
	hc := &cobra.Command{
		Use:   "hook",
		Short: "Install and run harness hooks",
	}

	var global bool
	installCmd := &cobra.Command{
		Use:   "install <claude|agy>",
		Short: "Install hooks for a harness in the current project or for this machine",
		Args:  cobra.ExactArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			harness := args[0]
			var installProject func(projectDir, relBin, dbPath string) error
			var installGlobal func(relBin, dbPath string) error
			switch harness {
			case runner.HarnessClaude:
				installProject, installGlobal = runner.InstallClaudeHooks, runner.InstallGlobalClaudeHooks
			case runner.HarnessAgy:
				installProject, installGlobal = runner.InstallAgyHooks, runner.InstallGlobalAgyHooks
			default:
				return opts.fail("hook", fmt.Sprintf("unsupported hook harness %q (want claude or agy)", harness))
			}
			if global {
				if err := installGlobal("", opts.dbPath); err != nil {
					return opts.fail("hook", err.Error())
				}
			} else {
				cwd, err := os.Getwd()
				if err != nil {
					return opts.fail("hook", err.Error())
				}
				if err := installProject(cwd, "", opts.dbPath); err != nil {
					return opts.fail("hook", err.Error())
				}
			}
			r := opts.report(opts.out)
			r.Note("hook", "installed "+harness+" hooks")
			return r.Flush()
		},
	}

	installCmd.Flags().BoolVar(&global, "global", false, "install into the user configuration of this machine instead of the current project")

	runCmd := &cobra.Command{
		Use:   "run <pre-tool-use|post-tool-use|pre-compact|post-compact|stop|user-prompt-submit|pre-invocation>",
		Short: "Run a hook handler reading JSON from stdin",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			event := args[0]
			data, err := io.ReadAll(os.Stdin)
			if err != nil {
				return opts.fail("hook", err.Error())
			}
			var in runner.HookInput
			if len(bytes.TrimSpace(data)) > 0 {
				if err := json.Unmarshal(data, &in); err != nil {
					return opts.fail("hook", fmt.Sprintf("invalid hook input: %v", err))
				}
			}
			envSession := os.Getenv("RELAJO_SESSION")
			in.JobID = os.Getenv(runner.JobEnvKey)
			in.MessagingSocket = os.Getenv("CLAUDE_CODE_MESSAGING_SOCKET")
			envRole := os.Getenv("RELAJO_ROLE")
			detectHeadless := func(store *runner.Store) bool {
				if envRole != "" || in.AgentID != "" {
					return false
				}
				kind, err := runner.KnownSessionKind(cmd.Context(), store, in, envSession)
				if err != nil {
					fmt.Fprintf(opts.errOut, "rel hook: cannot read session kind: %v\n", err)
				}
				switch kind {
				case runner.KindWorker:
					return true
				case runner.KindInteractive:
					return false
				}
				headless, err := runner.HarnessProcessIsHeadless(cmd.Context(), os.Getppid())
				if err != nil {
					fmt.Fprintf(opts.errOut, "rel hook: cannot inspect parent processes: %v\n", err)
				}
				return headless
			}
			detectRole := func(store *runner.Store) string {
				headless := detectHeadless(store)
				role, err := runner.SessionRole(in, runner.OriginSignals{
					Role:            envRole,
					Entrypoint:      os.Getenv("CLAUDE_CODE_ENTRYPOINT"),
					HeadlessProcess: headless,
				})
				if err != nil {
					fmt.Fprintf(opts.errOut, "rel hook: cannot read session origin: %v\n", err)
				}
				return role
			}
			classify := func(store *runner.Store) {
				if runner.SessionNeedsKind(cmd.Context(), store, in, envSession) {
					in.Kind = runner.KindForRole(detectRole(store))
				}
			}
			switch event {
			case runner.HookSessionStart:
				cfg, _, store, err := opts.openEnv()
				if err != nil {
					return opts.fail("hook", err.Error())
				}
				defer store.Close()
				classify(store)
				if err := runner.HandleSessionStart(cmd.Context(), store, in, envSession); err != nil {
					return opts.fail("hook", err.Error())
				}
				if in.Source == "compact" {
					out, err := runner.HandlePostCompact(cmd.Context(), store, cfg, nil, in, envSession)
					if err != nil {
						return opts.fail("hook", err.Error())
					}
					if len(out) > 0 {
						_, err = fmt.Fprintln(opts.out, string(out))
						return err
					}
				}
				return nil
			case runner.HookPostCompact:
				cfg, _, store, err := opts.openEnv()
				if err != nil {
					return opts.fail("hook", err.Error())
				}
				defer store.Close()
				out, err := runner.HandlePostCompact(cmd.Context(), store, cfg, nil, in, envSession)
				if err != nil {
					return opts.fail("hook", err.Error())
				}
				if len(out) > 0 {
					_, err = fmt.Fprintln(opts.out, string(out))
					return err
				}
				return nil
			case runner.HookSessionEnd:
				_, dbPath, store, err := opts.openEnv()
				if err != nil {
					return opts.fail("hook", err.Error())
				}
				if err := runner.HandleSessionEnd(cmd.Context(), store, in, envSession); err != nil {
					_ = store.Close()
					return opts.fail("hook", err.Error())
				}
				_ = store.Close()
				if sessID := in.EffectiveSessionID(envSession); sessID != "" {
					_ = runner.SpawnBackgroundSummarize("", dbPath, sessID, "exit")
				}
				return nil
			case runner.HookPreToolUse:
				var preStore *runner.Store
				if _, opened, openErr := opts.openEnvHeldUntilExit(); openErr == nil {
					preStore = opened
					classify(preStore)
					if sessID := in.EffectiveSessionID(envSession); sessID != "" {
						_ = runner.RecordHookSessionActivity(cmd.Context(), preStore, in, envSession, false, true)
					}
				}
				out, err := runner.HandlePreToolUseWithStore(cmd.Context(), preStore, in, detectRole(preStore), opts.namespace)
				if err != nil {
					return opts.fail("hook", err.Error())
				}
				if len(out) > 0 {
					_, err = fmt.Fprintln(opts.out, string(out))
					return err
				}
				return nil
			case runner.HookPostToolUse:
				cfg, err := runner.LoadConfig("")
				if err != nil {
					return opts.fail("hook", err.Error())
				}
				var postStore *runner.Store
				if _, heldUntilExit, openErr := opts.openStore(cfg); openErr == nil {
					postStore = heldUntilExit
				}
				out, err := runner.HandlePostToolUseWithStore(cmd.Context(), postStore, in, cfg, "", opts.namespace)
				if err != nil {
					return opts.fail("hook", err.Error())
				}
				if sessID := in.EffectiveSessionID(envSession); sessID != "" && postStore != nil {
					_ = runner.RecordHookSessionActivity(cmd.Context(), postStore, in, envSession, false, true)
					msgs, msgErr := postStore.TakeUndeliveredMessages(cmd.Context(), sessID)
					if msgErr != nil {
						return opts.fail("hook", msgErr.Error())
					}
					if len(msgs) > 0 {
						out, err = runner.AppendPostToolUseMessages(out, runner.FormatMessages(msgs))
						if err != nil {
							return opts.fail("hook", err.Error())
						}
					}
				}
				if len(out) > 0 {
					_, err = fmt.Fprintln(opts.out, string(out))
					return err
				}
				return nil
			case runner.HookUserPromptSubmit:
				cfg, store, err := opts.openEnvHeldUntilExit()
				if err != nil {
					return opts.fail("hook", err.Error())
				}
				classify(store)
				_ = runner.RecordHookSessionActivity(cmd.Context(), store, in, envSession, true, false)
				out, err := runner.HandlePreTurnWithCommitments(cmd.Context(), store, cfg, nil, "UserPromptSubmit", in, envSession)
				if err != nil {
					return opts.fail("hook", err.Error())
				}
				if len(out) > 0 {
					_, err = fmt.Fprintln(opts.out, string(out))
					return err
				}
				return nil
			case runner.HookPreInvocation:
				cfg, store, err := opts.openEnvHeldUntilExit()
				if err != nil {
					return opts.fail("hook", err.Error())
				}
				classify(store)
				_ = runner.RecordHookSessionActivity(cmd.Context(), store, in, envSession, true, false)
				if in.CamelCase {
					if err := store.BindLaunchAlias(cmd.Context(), os.Getenv(runner.LaunchAliasEnvKey), in.SessionID); err != nil {
						return opts.fail("hook", err.Error())
					}
				}
				var out []byte
				if in.CamelCase {
					out, err = runner.HandleCamelPreInvocation(cmd.Context(), store, cfg, nil, in, envSession)
				} else {
					out, err = runner.HandlePreTurnWithCommitments(cmd.Context(), store, cfg, nil, "PreInvocation", in, envSession)
				}
				if err != nil {
					return opts.fail("hook", err.Error())
				}
				if len(out) > 0 {
					_, err = fmt.Fprintln(opts.out, string(out))
					return err
				}
				return nil
			case runner.HookPreCompact:
				cfg, dbPath, store, err := opts.openEnv()
				if err != nil {
					return opts.fail("hook", err.Error())
				}
				text, err := runner.HandlePreCompact(cmd.Context(), store, cfg, in, time.Now())
				_ = store.Close()
				if err != nil {
					return opts.fail("hook", err.Error())
				}
				if sessID := in.EffectiveSessionID(envSession); sessID != "" {
					_ = runner.SpawnBackgroundSummarize("", dbPath, sessID, "compaction")
				}
				if text != "" {
					_, err = io.WriteString(opts.out, text)
					return err
				}
				return nil
			case runner.HookStop:
				cfg, dbPath, store, err := opts.openEnv()
				if err != nil {
					return opts.fail("hook", err.Error())
				}
				if in.SessionID == "" && envSession != "" {
					in.SessionID = envSession
				}
				if err := runner.HandleStop(cmd.Context(), store, in); err != nil {
					_ = store.Close()
					return opts.fail("hook", err.Error())
				}
				var out []byte
				if in.CamelCase {
					out, err = runner.HandleCamelStop(cmd.Context(), store, cfg, nil, in, envSession)
				} else {
					out, err = runner.HandleStopMessages(cmd.Context(), store, in, envSession)
				}
				_ = store.Close()
				if err != nil {
					return opts.fail("hook", err.Error())
				}
				if sessID := in.EffectiveSessionID(envSession); sessID != "" {
					_ = runner.SpawnBackgroundSummarize("", dbPath, sessID, "stop")
				}
				if len(out) > 0 {
					_, err = fmt.Fprintln(opts.out, string(out))
					return err
				}
				return nil
			default:
				return opts.fail("hook", fmt.Sprintf("unsupported hook event %q", event))
			}
		},
	}

	hc.AddCommand(installCmd, runCmd)
	return hc
}

func messageCmd(opts *appOpts) *cobra.Command {
	mc := &cobra.Command{
		Use:   "message",
		Short: "Send, list and hand off messages between sessions",
	}

	var wake, attachTar, needsOwner bool
	var attachments []string
	var thenNotify, fromSession, messageID string
	sendCmd := &cobra.Command{
		Use:   "send <session or job id> <text>",
		Short: "Send a message to a session or a job's session",
		Args:  cobra.MinimumNArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			target := args[0]
			text := strings.Join(args[1:], " ")
			cfg, dbPath, store, err := opts.openEnv()
			if err != nil {
				return opts.fail("message", err.Error())
			}
			defer store.Close()
			sender := fromSession
			if sender == "" {
				sender = os.Getenv("RELAJO_SESSION")
			}
			var tarReader io.Reader
			if attachTar {
				tarReader = os.Stdin
			}
			res, err := runner.SendPeerMessage(cmd.Context(), store, cfg, runner.PeerMessageOptions{
				DBPath:     dbPath,
				Sender:     sender,
				Target:     target,
				Body:       text,
				MessageID:  messageID,
				Attach:     attachments,
				AttachTar:  tarReader,
				Wake:       wake,
				ThenNotify: thenNotify,
				NeedsOwner: needsOwner,
				WakeRunner: runner.ExecResumeRunner{},
				Logger:     log.New(opts.errOut, "", log.LstdFlags),
				Now:        time.Now(),
			})
			if err != nil {
				return opts.fail(target, err.Error())
			}
			if _, err := fmt.Fprintln(opts.out, res.Message.ID); err != nil {
				return err
			}
			if res.Handoff != nil {
				fmt.Fprintf(opts.errOut, "handoff=%s\n", res.Handoff.ID)
			}
			if res.TargetSession.Harness == runner.HarnessCodex && !res.Remote && !res.Wake.Delivered {
				fmt.Fprintln(opts.errOut, "codex has no message delivery yet")
			}
			return nil
		},
	}
	sendCmd.Flags().BoolVar(&wake, "wake", false, "wake an idle or interactive session safely using its harness transport")
	sendCmd.Flags().StringArrayVar(&attachments, "attach", nil, "file to attach with the message (repeatable)")
	sendCmd.Flags().BoolVar(&attachTar, "attach-tar", false, "read attached files as a tar stream from stdin")
	sendCmd.Flags().StringVar(&thenNotify, "then-notify", "", "session UUID or alias to notify automatically when this handoff is marked done")
	sendCmd.Flags().BoolVar(&needsOwner, "needs-owner", false, "mark message as requiring owner approval in rel message inbox --owner")
	sendCmd.Flags().StringVar(&fromSession, "from", "", "sender session UUID or alias override")
	sendCmd.Flags().StringVar(&messageID, "message-id", "", "explicit message identifier")

	var sessionFilter string
	var listLimit int
	var listFull bool
	listCmd := &cobra.Command{
		Use:   "list",
		Short: "List messages",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			_, _, store, err := opts.openEnv()
			if err != nil {
				return opts.fail("message", err.Error())
			}
			defer store.Close()
			if sessionFilter, err = store.ResolveAlias(cmd.Context(), sessionFilter); err != nil {
				return opts.fail("message", err.Error())
			}
			msgs, err := store.ListMessages(cmd.Context(), sessionFilter)
			if err != nil {
				return opts.fail("message", err.Error())
			}
			total := len(msgs)
			previewed := !listFull && !cmd.Flags().Changed("limit")
			slices.Reverse(msgs)
			msgs, truncatedMsg, err := applyListLimit(msgs, listLimit, listFull, "messages")
			if err != nil {
				return opts.fail("message", err.Error())
			}
			slices.Reverse(msgs)
			r := opts.report(opts.out)
			for _, m := range msgs {
				status := "undelivered"
				if m.DeliveredAt.Valid {
					status = "delivered"
				}
				sender := m.SenderSessionID
				if sender == "" {
					sender = "-"
				}
				alias, err := store.AliasField(cmd.Context(), "receiver_alias", m.SessionID)
				if err != nil {
					return opts.fail("message", err.Error())
				}
				var body string
				if previewed {
					body, _ = runner.TruncateRunes(m.Body, runner.ListPreviewRunes)
				} else if body, err = runner.InjectedMessageBody(store.Path, m); err != nil {
					return opts.fail("message", err.Error())
				}
				r.Note(m.ID, fmt.Sprintf("sender=%s receiver=%s%s status=%s text=%q", sender, m.SessionID, alias, status, body))
			}
			render := func(shown int, notice string) *runner.Report {
				out := opts.report(opts.out)
				out.Findings = append(out.Findings, r.Findings[len(r.Findings)-shown:]...)
				if notice != "" {
					out.Warning("truncated", notice)
				}
				return out
			}
			shown := len(msgs)
			if previewed {
				notice := func(n int) string {
					if n < total {
						return truncationMessage(n, total, "messages")
					}
					return ""
				}
				shown, err = runner.FitRows(shown, func(n int) (bool, error) { return render(n, notice(n)).FitsDefaultOutput() })
				if err != nil {
					return opts.fail("message", err.Error())
				}
				truncatedMsg = notice(shown)
			}
			return render(shown, truncatedMsg).Flush()
		},
	}
	listCmd.Flags().StringVar(&sessionFilter, "session", "", "filter messages by receiver session id")
	listCmd.Flags().IntVar(&listLimit, "limit", runner.DefaultListLimit, "maximum recent messages to return, bulky bodies as a preview and file path (0 for unlimited)")
	listCmd.Flags().BoolVar(&listFull, "full", false, "return all messages, bulky bodies as a preview and file path")

	mc.AddCommand(sendCmd, listCmd, inboxCmd(opts), handoffCmd(opts))
	return mc
}

func meterCmd(opts *appOpts) *cobra.Command {
	mc := &cobra.Command{
		Use:   "meter",
		Short: "Inspect account usage meters",
	}
	mc.AddCommand(meterListCmd(opts))
	return mc
}

func jobCommitmentCmds(opts *appOpts) []*cobra.Command {
	addCmd := &cobra.Command{
		Use:   "add <job id> <words>",
		Short: "Record a commitment for a job",
		Args:  cobra.MinimumNArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			if os.Getenv("RELAJO_ROLE") == "worker" {
				return opts.fail("commitment", "refused: rel commitment add cannot run inside a worker")
			}
			jobID := args[0]
			body := strings.Join(args[1:], " ")
			_, _, store, err := opts.openEnv()
			if err != nil {
				return opts.fail("commitment", err.Error())
			}
			defer store.Close()
			p, err := store.AddPromise(cmd.Context(), opts.namespace, jobID, body)
			if err != nil {
				return opts.fail("commitment", err.Error())
			}
			_, err = fmt.Fprintln(opts.out, p.ID)
			return err
		},
	}

	doneCmd := &cobra.Command{
		Use:   "done <id>",
		Short: "Close a commitment recorded for a job",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			id := args[0]
			_, _, store, err := opts.openEnv()
			if err != nil {
				return opts.fail(id, err.Error())
			}
			defer store.Close()
			if _, err := store.DonePromise(cmd.Context(), id); err != nil {
				if errors.Is(err, sql.ErrNoRows) {
					return opts.fail(id, "commitment not found")
				}
				return opts.fail(id, err.Error())
			}
			r := opts.report(opts.out)
			r.Note(id, "done")
			return r.Flush()
		},
	}

	return []*cobra.Command{addCmd, doneCmd}
}

func reviewCmd(opts *appOpts) *cobra.Command {
	var jobID, harness, model, effort string
	var printOnly bool
	cmd := &cobra.Command{
		Use:   "review --job <id> --harness <claude|codex|agy>",
		Short: "Review a job blind with a different model family",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if jobID == "" {
				return opts.fail("review", "job id is required")
			}
			if !runner.ValidHarness(harness) {
				return opts.fail(jobID, fmt.Sprintf("unsupported harness %q", harness))
			}
			reviewEffort, err := runner.ValidateEffort(effort)
			if err != nil {
				return opts.fail(jobID, err.Error())
			}
			cfg, dbPath, store, err := opts.openEnv()
			if err != nil {
				return opts.fail(jobID, err.Error())
			}
			_, err = store.GetJob(cmd.Context(), jobID)
			if err != nil {
				_ = store.Close()
				if errors.Is(err, sql.ErrNoRows) {
					return opts.fail(jobID, "job not found")
				}
				return opts.fail(jobID, err.Error())
			}
			sessions, err := store.ListJobSessions(cmd.Context(), jobID)
			if err != nil {
				_ = store.Close()
				return opts.fail(jobID, err.Error())
			}
			promises, err := store.ListPromises(cmd.Context(), jobID)
			if err != nil {
				_ = store.Close()
				return opts.fail(jobID, err.Error())
			}
			_ = store.Close()
			artifacts, err := runner.ListJobArtifacts(dbPath, jobID)
			if err != nil {
				return opts.fail(jobID, err.Error())
			}
			var missing []string
			if len(sessions) == 0 {
				missing = append(missing, "worker session")
			}
			if len(artifacts) == 0 {
				missing = append(missing, "artifact")
			}
			if len(promises) == 0 {
				missing = append(missing, "commitment")
			}
			if len(missing) > 0 {
				return opts.fail(jobID, "review refused: missing "+strings.Join(missing, ", "))
			}
			launch := runner.LaunchSelection{Model: model}
			if model == "" && !printOnly {
				launch, err = opts.selectLaunch(cmd.Context(), harness, runner.TierCheap, runner.TierReview)
				if err != nil {
					return opts.fail(jobID, err.Error())
				}
			}
			if err := runner.CheckReviewFamily(harness, launch.Model, sessions); err != nil {
				return opts.fail(jobID, err.Error())
			}
			prompt := runner.BuildReviewPrompt(promises, artifacts)
			if printOnly {
				_, err := io.WriteString(opts.out, prompt)
				return err
			}
			hc, err := runner.BuildReviewCommand(harness, launch.Model, reviewEffort, prompt, cfg)
			if err != nil {
				return opts.fail(jobID, err.Error())
			}
			hc.Env = append(hc.Env, launch.Env...)
			accountEnv, err := runner.AccountEnv(cmd.Context(), cfg, launch.Account)
			if err != nil {
				return opts.fail(jobID, err.Error())
			}
			reviewDir, err := runner.PrepareReviewDir(dbPath, jobID, artifacts)
			if err != nil {
				return opts.fail(jobID, err.Error())
			}
			execCmd := exec.CommandContext(cmd.Context(), hc.Args[0], hc.Args[1:]...)
			execCmd.Dir = reviewDir
			execCmd.Env = runner.BlindReviewEnviron(slices.Concat(os.Environ(), accountEnv), hc.Env)
			if err := hc.PrepareLeanAgent(execCmd.Environ()); err != nil {
				return opts.fail(jobID, errors.Join(err, os.RemoveAll(reviewDir)).Error())
			}
			execCmd.Stdin = os.Stdin
			execCmd.Stdout = opts.out
			execCmd.Stderr = opts.errOut
			runErr := execCmd.Run()
			cleanErr := os.RemoveAll(reviewDir)
			if runErr != nil || cleanErr != nil {
				return opts.fail(jobID, errors.Join(runErr, cleanErr).Error())
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&jobID, "job", "", "job id to review")
	cmd.Flags().StringVar(&harness, "harness", "", "reviewer harness (claude, codex, agy)")
	cmd.Flags().StringVar(&model, "model", "", "reviewer model (default: the [tiers.cheap] model, else the [tiers.review] model)")
	cmd.Flags().StringVar(&effort, "effort", "", "reasoning effort (low, medium, high)")
	cmd.Flags().BoolVar(&printOnly, "print", false, "print review prompt without starting reviewer")
	_ = cmd.MarkFlagRequired("job")
	_ = cmd.MarkFlagRequired("harness")
	return cmd
}

func run(args []string, out, errOut io.Writer) int {
	opts := &appOpts{
		out:    out,
		errOut: errOut,
	}
	cmd := command(opts)
	cmd.SetArgs(args)
	cmd.SetOut(out)
	cmd.SetErr(errOut)
	if err := cmd.Execute(); err != nil {
		var coded exitCodeError
		if errors.As(err, &coded) {
			return coded.code
		}
		if !errors.Is(err, errReported) {
			r := opts.report(out)
			r.Error("rel", err.Error())
			_ = r.Flush()
		}
		return 1
	}
	return 0
}

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}
