package runner

import (
	"encoding/json"
	"fmt"

	"github.com/google/uuid"
)

type InteractiveLaunch struct {
	Harness string
	Mode    string
	Model   string
	Effort  string
	RelBin  string
	DBPath  string
	Alias   string

	AllowBypass bool
}

func BuildInteractiveCommand(launch InteractiveLaunch) (HarnessCommand, error) {
	if !ValidHarness(launch.Harness) {
		return HarnessCommand{}, fmt.Errorf("unsupported harness %q", launch.Harness)
	}
	if err := validateMode(launch.Mode); err != nil {
		return HarnessCommand{}, err
	}
	if launch.Effort != "" {
		if _, err := ValidateEffort(launch.Effort); err != nil {
			return HarnessCommand{}, err
		}
	}
	hc := HarnessCommand{
		Args: append([]string{launch.Harness}, modelSelectionArgs(launch.Harness, launch.Model, launch.Effort)...),
		Env:  []string{"RELAJO_ROLE=" + launch.Mode},
	}
	switch launch.Harness {
	case HarnessClaude:
		settings, err := claudeLaunchSettings(launch.RelBin, launch.DBPath)
		if err != nil {
			return HarnessCommand{}, err
		}
		hc.Session = uuid.NewString()
		hc.Env = append(hc.Env, "RELAJO_SESSION="+hc.Session)
		hc.Args = append(hc.Args, subagentDisablingArgs(launch.Harness, launch.Mode)...)
		if launch.AllowBypass {
			hc.Env = append(hc.Env, claudeBypassEnv)
			hc.Args = append(hc.Args, claudeBypassArgs()...)
		}
		hc.Args = append(hc.Args, "--settings", settings, "--session-id", hc.Session)
	case HarnessCodex:
		hc.Args = append(hc.Args, subagentDisablingArgs(launch.Harness, launch.Mode)...)
		if launch.AllowBypass {
			hc.Args = append(hc.Args, codexBypassFlag)
		}
	case HarnessAgy:
		if launch.Mode == RoleOrchestrator {
			hc.Warnings = append(hc.Warnings, "agy has no switch to disable subagents")
		}
		if launch.AllowBypass {
			hc.Args = append(hc.Args, agySkipPermissionsFlag)
		}
		if launch.Alias != "" {
			hc.Env = append(hc.Env, launchAliasEnv(launch.Alias))
		}
	}
	return hc, nil
}

func ResumeInMode(resume HarnessCommand, harness, mode string) (HarnessCommand, error) {
	if err := validateMode(mode); err != nil {
		return HarnessCommand{}, err
	}
	resume.Args = append(resume.Args, subagentDisablingArgs(harness, mode)...)
	resume.Env = append(resume.Env, "RELAJO_ROLE="+mode)
	return resume, nil
}

func validateMode(mode string) error {
	if mode != RoleOrchestrator && mode != RoleDirect {
		return fmt.Errorf("invalid mode %q: want %s or %s", mode, RoleOrchestrator, RoleDirect)
	}
	return nil
}

func subagentDisablingArgs(harness, mode string) []string {
	if mode != RoleOrchestrator {
		return nil
	}
	switch harness {
	case HarnessClaude:
		return []string{"--disallowedTools", "Agent"}
	case HarnessCodex:
		return []string{"-c", "features.multi_agent=false"}
	}
	return nil
}

func claudeLaunchSettings(relBin, dbPath string) (string, error) {
	root := map[string]any{}
	if err := mergeProjectHooks(root, relBin, dbPath, claudeHookSpecs()); err != nil {
		return "", err
	}
	encoded, err := json.Marshal(root)
	return string(encoded), err
}
