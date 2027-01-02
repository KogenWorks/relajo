package runner

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

const poolHarness = "pool"

const ReasonCandidateOrder = "candidate order"

var errCapabilityMissing = errors.New("is not registered on this machine or any configured host")

func (t Tier) IsPool() bool {
	return len(t.Candidates) > 0
}

func (t Tier) Options() []Candidate {
	if t.IsPool() {
		return t.Candidates
	}
	return []Candidate{{Harness: t.Harness, Model: t.Model, Effort: t.Effort, Capability: t.Capability}}
}

func (t Tier) Matching(harness, model string) []Candidate {
	return slices.DeleteFunc(slices.Clone(t.Candidates), func(c Candidate) bool {
		return harness != "" && c.Harness != harness || model != "" && c.Model != model
	})
}

func (c Candidate) label() string {
	return c.Harness + "/" + c.Model
}

type poolChoice struct {
	Candidate    Candidate
	Decision     AccountDecision
	WaitReason   string
	QuotaBlocked bool
}

func chooseCandidate(cfg Config, tier string, candidates []Candidate, readings []UsageReading, now time.Time,
	capabilityBlocker func(Candidate) (string, error),
) (poolChoice, error) {
	var best poolChoice
	var blocked []string
	quotaBlocked, tied := false, false
	for _, candidate := range candidates {
		reason, err := capabilityBlocker(candidate)
		if err != nil {
			return poolChoice{}, err
		}
		if reason == "" {
			decision := SelectAccount(cfg, candidate.Harness, candidate.Model, readings, now)
			if decision.Selected {
				reset, bestReset := decision.WeeklyReset, best.Decision.WeeklyReset
				switch {
				case !best.Decision.Selected || reset > 0 && (bestReset == 0 || reset < bestReset):
					best, tied = poolChoice{Candidate: candidate, Decision: decision}, false
				case reset == bestReset:
					tied = true
				}
				continue
			}
			reason, quotaBlocked = decision.WaitReason, true
		}
		blocked = append(blocked, candidate.label()+": "+reason)
	}
	if !best.Decision.Selected {
		return poolChoice{
			WaitReason:   fmt.Sprintf("tier %s: no candidate available: %s", tier, strings.Join(blocked, "; ")),
			QuotaBlocked: quotaBlocked,
		}, nil
	}
	reset := time.Unix(best.Decision.WeeklyReset, 0).UTC().Format(time.RFC3339)
	switch {
	case best.Decision.WeeklyReset == 0:
		best.Decision.Reason = ReasonMissingReset + "; " + ReasonCandidateOrder
	case tied:
		best.Decision.Reason = "tie-break by " + ReasonCandidateOrder + "; weekly reset " + reset
	default:
		best.Decision.Reason = ReasonEarliestReset + " " + reset
	}
	return best, nil
}

func (s *Store) reusableCandidates(ctx context.Context, alias string, candidates []Candidate) ([]Candidate, error) {
	if alias == "" {
		return nil, nil
	}
	sess, found, err := s.aliasedSession(ctx, alias)
	if err != nil || !found {
		return nil, err
	}
	return slices.DeleteFunc(slices.Clone(candidates), func(c Candidate) bool {
		return c.Harness != sess.Harness || !sameModel(sess.Model, c.Model)
	}), nil
}

func choosePreferred(cfg Config, tier string, preferred, candidates []Candidate, readings []UsageReading, now time.Time,
	capabilityBlocker func(Candidate) (string, error),
) (poolChoice, error) {
	if len(preferred) > 0 {
		choice, err := chooseCandidate(cfg, tier, preferred, readings, now, capabilityBlocker)
		if err != nil || choice.Decision.Selected {
			return choice, err
		}
	}
	return chooseCandidate(cfg, tier, candidates, readings, now, capabilityBlocker)
}

type PoolRequest struct {
	Tier       Tier
	Harness    string
	Model      string
	Capability string
	Host       string
	Alias      string
	Preview    bool
}

type PoolRoute struct {
	Candidate  Candidate
	Route      Route
	Decision   AccountDecision
	WaitReason string
}

func (s Spawner) RoutePool(ctx context.Context, req PoolRequest) (PoolRoute, error) {
	routes := map[Candidate]Route{}
	var candidates []Candidate
	var missing []error
	for _, candidate := range req.Tier.Matching(req.Harness, req.Model) {
		if !req.Preview {
			route, err := s.Route(ctx, cmp.Or(req.Capability, candidate.Capability), req.Host)
			if errors.Is(err, errCapabilityMissing) {
				missing = append(missing, fmt.Errorf("%s: %w", candidate.label(), err))
				continue
			}
			if err != nil {
				return PoolRoute{}, err
			}
			routes[candidate] = route
		}
		candidates = append(candidates, candidate)
	}
	if len(candidates) == 0 {
		return PoolRoute{}, errors.Join(missing...)
	}
	readings, err := s.Store.ListUsageReadings(ctx)
	if err != nil {
		return PoolRoute{}, err
	}
	preferred, err := s.Store.reusableCandidates(ctx, req.Alias, candidates)
	if err != nil {
		return PoolRoute{}, err
	}
	choice, err := choosePreferred(s.Config, req.Tier.Name, preferred, candidates, readings, s.Store.nowTime(),
		func(Candidate) (string, error) { return "", nil })
	if err != nil {
		return PoolRoute{}, err
	}
	if !choice.Decision.Selected {
		local := slices.IndexFunc(candidates, func(c Candidate) bool { return !routes[c].Remote })
		choice.Candidate = candidates[max(local, 0)]
	}
	return PoolRoute{Candidate: choice.Candidate, Route: routes[choice.Candidate], Decision: choice.Decision, WaitReason: choice.WaitReason}, nil
}

func (r PoolRoute) SpawnRequest(pool PoolRequest, req SpawnRequest) SpawnRequest {
	req.Route = r.Route
	if r.Route.Remote {
		req.Harness, req.Model = r.Candidate.Harness, r.Candidate.Model
		req.Effort = cmp.Or(req.Effort, r.Candidate.Effort)
		return req
	}
	req.Harness, req.Model = poolHarness, pool.Model
	req.PoolHarness, req.PoolCapability = pool.Harness, pool.Capability
	return req
}

type poolCommand struct {
	prefix []string
	flags  map[string]string
	task   []string
	mcp    bool
	reuse  bool
}

func parsePoolCommand(command []string) (poolCommand, bool) {
	for i := 0; i+2 < len(command); i++ {
		if command[i] != "sessions" || command[i+1] != "start" || command[i+2] != poolHarness {
			continue
		}
		parsed := poolCommand{prefix: command[:i+2], flags: map[string]string{}}
		rest := command[i+3:]
		for len(rest) >= 2 && rest[0] != "--" {
			if rest[0] == mcpFlag {
				parsed.mcp = true
				rest = rest[1:]
				continue
			}
			if rest[0] == reuseFlag {
				parsed.reuse = true
				rest = rest[1:]
				continue
			}
			parsed.flags[rest[0]] = rest[1]
			rest = rest[2:]
		}
		parsed.task = rest
		return parsed, true
	}
	return poolCommand{}, false
}

func (p poolCommand) resolve(candidate Candidate) []string {
	command := append(slices.Clone(p.prefix), candidate.Harness,
		"--effort", cmp.Or(p.flags["--effort"], candidate.Effort), "--model", candidate.Model)
	if alias := p.flags["--alias"]; alias != "" {
		command = append(command, "--alias", alias)
	}
	if p.reuse {
		command = append(command, reuseFlag)
	}
	if profile := p.flags[profileFlag]; profile != "" {
		command = append(command, profileFlag, profile)
	}
	if p.mcp {
		command = append(command, mcpFlag)
	}
	return append(command, p.task...)
}

type poolDispatch struct {
	poolChoice
	job Job
}

func (s *Server) routePoolJob(ctx context.Context, job Job, tier Tier, host string, readings []UsageReading, now time.Time) (poolDispatch, error) {
	command, spawned := parsePoolCommand(job.Command)
	candidates, capability := tier.Candidates, job.Capability
	if spawned {
		candidates, capability = tier.Matching(command.flags["--harness"], command.flags["--model"]), command.flags["--capability"]
	}
	var preferred []Candidate
	if command.reuse {
		var err error
		if preferred, err = s.Store.reusableCandidates(ctx, command.flags["--alias"], candidates); err != nil {
			return poolDispatch{}, err
		}
	}
	choice, err := choosePreferred(s.Config, tier.Name, preferred, candidates, readings, now, func(c Candidate) (string, error) {
		return s.Store.claimBlocker(ctx, host, Job{Capability: cmp.Or(capability, c.Capability)})
	})
	if err != nil {
		return poolDispatch{}, err
	}
	if spawned && choice.Decision.Selected {
		job.Command = command.resolve(choice.Candidate)
		job.Capability = cmp.Or(capability, choice.Candidate.Capability)
	}
	return poolDispatch{poolChoice: choice, job: job}, nil
}

func (s *Server) holdForPool(ctx context.Context, job Job, choice poolChoice, now time.Time) {
	if !choice.QuotaBlocked {
		s.holdQueuedJob(ctx, job, choice.WaitReason, choice.WaitReason)
		return
	}
	s.holdForMeter(ctx, job, "", choice.WaitReason, now)
}
