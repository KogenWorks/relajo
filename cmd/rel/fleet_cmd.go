package main

import (
	"fmt"
	"strings"

	"github.com/KogenWorks/relajo/runner"
	"github.com/spf13/cobra"
)

func (o *appOpts) fleetSnapshot(cmd *cobra.Command, localOnly, full, refresh bool) (runner.FleetSnapshot, error) {
	cfg, _, store, err := o.openEnv()
	if err != nil {
		return runner.FleetSnapshot{}, err
	}
	defer store.Close()
	namespace := ""
	if cmd.Flags().Changed("namespace") {
		namespace = o.namespace
	}
	return runner.FleetQuery{Store: store, Config: cfg, Namespace: namespace, LocalOnly: localOnly, Full: full, Refresh: refresh}.Snapshot(cmd.Context())
}

func (o *appOpts) fleetHosts(cmd *cobra.Command, refresh bool) ([]runner.FleetHost, error) {
	cfg, _, store, err := o.openEnv()
	if err != nil {
		return nil, err
	}
	defer store.Close()
	namespace := ""
	if cmd.Flags().Changed("namespace") {
		namespace = o.namespace
	}
	return runner.FleetQuery{Store: store, Config: cfg, Namespace: namespace, Refresh: refresh}.Hosts(cmd.Context())
}

func fleetCmd(opts *appOpts) *cobra.Command {
	var localOnly, asJSON, full, refresh bool
	cmd := &cobra.Command{
		Use:   "fleet",
		Short: "Show hosts, capacity, tiers, meters and the live orchestration tree",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			snapshot, err := opts.fleetSnapshot(cmd, localOnly, full, refresh)
			if err != nil {
				return opts.fail("fleet", err.Error())
			}
			if asJSON {
				hosts := snapshot.Hosts
				if hosts == nil {
					hosts = []runner.FleetHost{}
				}
				tiers := snapshot.Tiers
				if tiers == nil {
					tiers = []runner.FleetTier{}
				}
				nodes := snapshot.Nodes
				if nodes == nil {
					nodes = []runner.FleetNode{}
				}
				return writeJSON(opts.out, struct {
					Hosts        []runner.FleetHost `json:"hosts"`
					Tiers        []runner.FleetTier `json:"tiers"`
					Nodes        []runner.FleetNode `json:"nodes"`
					OmittedNodes int                `json:"omitted_nodes,omitempty"`
				}{
					Hosts:        hosts,
					Tiers:        tiers,
					Nodes:        nodes,
					OmittedNodes: snapshot.OmittedNodes,
				})
			}
			if opts.jsonl {
				return snapshot.WriteJSONL(opts.out)
			}
			_, err = fmt.Fprintln(opts.out, snapshot.Text())
			return err
		},
	}
	cmd.Flags().BoolVar(&localOnly, "local", false, "describe only this machine, without contacting other hosts")
	cmd.Flags().BoolVar(&asJSON, "json", false, "emit the fleet snapshot as one JSON object")
	cmd.Flags().BoolVar(&full, "full", false, "return complete fleet output without bounding")
	cmd.Flags().BoolVar(&refresh, "refresh", false, "probe remote hosts live over SSH and refresh the cache")
	return cmd
}

func hostListCmd(opts *appOpts) *cobra.Command {
	var refresh bool
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List this machine and the configured hosts with their reachability",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			hosts, err := opts.fleetHosts(cmd, refresh)
			if err != nil {
				return opts.fail("host", err.Error())
			}
			r := opts.report(opts.out)
			for _, host := range hosts {
				names := make([]string, len(host.Capabilities))
				for i, capability := range host.Capabilities {
					names[i] = capability.Name
				}
				msg := fmt.Sprintf("location=%s reachable=%t capabilities=%s", host.Location, host.Reachable, strings.Join(names, ","))
				if host.SSH != "" {
					msg += " ssh=" + host.SSH
				}
				if host.Error != "" {
					msg += fmt.Sprintf(" error=%q", host.Error)
				}
				r.Note("host:"+host.Name, msg)
			}
			return r.Flush()
		},
	}
	cmd.Flags().BoolVar(&refresh, "refresh", false, "probe remote hosts live over SSH and refresh the cache")
	return cmd
}

func capabilityListCmd(opts *appOpts) *cobra.Command {
	var refresh bool
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List capabilities per host with used and maximum slots",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			hosts, err := opts.fleetHosts(cmd, refresh)
			if err != nil {
				return opts.fail("capability", err.Error())
			}
			r := opts.report(opts.out)
			for _, host := range hosts {
				if !host.Reachable {
					r.Warning("host:"+host.Name, fmt.Sprintf("unreachable error=%q", host.Error))
				}
				for _, capability := range host.Capabilities {
					r.Note("capability:"+host.Name+":"+capability.Name, fmt.Sprintf("host=%s %s", host.Name, capability.Slots()))
				}
			}
			return r.Flush()
		},
	}
	cmd.Flags().BoolVar(&refresh, "refresh", false, "probe remote hosts live over SSH and refresh the cache")
	return cmd
}
