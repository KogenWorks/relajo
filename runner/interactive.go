package runner

import (
	"encoding/json"
	"fmt"

	"github.com/google/uuid"
)

const (
	nativeSubagentMatcher = "Agent|Task"
	claudePreToolUseEvent = "PreToolUse"
)

type InteractiveLaunch struct {
	Harness string
	Mode    string
	Model   string
	Effort  string
	RelBin  string
	DBPath  string

	AllowBypass bool
}

func BuildInteractiveCommand(launch InteractiveLaunch) (HarnessCommand, error) {
	if !ValidHarness(launch.Harness) {
		return HarnessCommand{}, fmt.Errorf("unsupported harness %q", launch.Harness)
	}
	if launch.Mode != RoleOrchestrator && launch.Mode != RoleDirect {
		return HarnessCommand{}, fmt.Errorf("invalid mode %q: want %s or %s", launch.Mode, RoleOrchestrator, RoleDirect)
	}
	if launch.Effort != "" {
		if _, err := ValidateEffort(launch.Effort); err != nil {
			return HarnessCommand{}, err
		}
	}
	orchestrator := launch.Mode == RoleOrchestrator
	hc := HarnessCommand{
		Args: append([]string{launch.Harness}, modelSelectionArgs(launch.Harness, launch.Model, launch.Effort)...),
		Env:  []string{"RELAJO_ROLE=" + launch.Mode},
	}
	switch launch.Harness {
	case HarnessClaude:
		settings, err := claudeLaunchSettings(launch.RelBin, launch.DBPath, orchestrator)
		if err != nil {
			return HarnessCommand{}, err
		}
		hc.Session = uuid.NewString()
		hc.Env = append(hc.Env, "RELAJO_SESSION="+hc.Session)
		if orchestrator {
			hc.Args = append(hc.Args, "--disallowedTools", "Agent")
		}
		if launch.AllowBypass {
			hc.Env = append(hc.Env, claudeBypassEnv)
			hc.Args = append(hc.Args, claudeBypassArgs()...)
		}
		hc.Args = append(hc.Args, "--settings", settings, "--session-id", hc.Session)
	case HarnessCodex:
		if orchestrator {
			hc.Args = append(hc.Args, "-c", "features.multi_agent=false")
		}
		if launch.AllowBypass {
			hc.Args = append(hc.Args, codexBypassFlag)
		}
	case HarnessAgy:
		if orchestrator {
			hc.Warnings = append(hc.Warnings, "agy has no switch to disable subagents")
		}
		if launch.AllowBypass {
			hc.Args = append(hc.Args, agySkipPermissionsFlag)
		}
	}
	return hc, nil
}

func claudeLaunchSettings(relBin, dbPath string, orchestrator bool) (string, error) {
	root := map[string]any{}
	if err := mergeProjectHooks(root, relBin, dbPath, claudeHookSpecs()); err != nil {
		return "", err
	}
	if orchestrator {
		hooks, err := objectAt(root, "hooks")
		if err != nil {
			return "", err
		}
		entries, ok := hooks[claudePreToolUseEvent].([]any)
		if !ok {
			return "", fmt.Errorf("hooks.%s: got %T, want a list", claudePreToolUseEvent, hooks[claudePreToolUseEvent])
		}
		hooks[claudePreToolUseEvent] = append(entries, claudeHookEntry{
			Matcher: nativeSubagentMatcher,
			Hooks:   []claudeHookDef{{Type: "command", Command: hookCommand(relBin, dbPath, HookPreToolUse)}},
		})
	}
	encoded, err := json.Marshal(root)
	return string(encoded), err
}
