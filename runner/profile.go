package runner

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
)

const ProfileMCPNone = "none"

type Profile struct {
	Name            string
	SystemPrompt    string
	Tools           []string
	DisallowedTools []string
	MCP             string
	Skills          bool
	SettingSources  []string
}

func (c Config) LookupProfile(name, harness string, withMCP bool) (Profile, error) {
	profile, ok := c.Profiles[name]
	if !ok {
		return Profile{}, fmt.Errorf("unknown profile %q: add a [profiles.%s] table to %s (defined profiles: %s)",
			name, name, c.Path, strings.Join(slices.Sorted(maps.Keys(c.Profiles)), ", "))
	}
	if harness != HarnessClaude {
		return Profile{}, fmt.Errorf("profile %q needs a %s worker, not %q", name, HarnessClaude, harness)
	}
	if withMCP && profile.MCP == ProfileMCPNone {
		return Profile{}, fmt.Errorf("profile %q sets mcp = %q, so Relajo MCP cannot be asked for", name, ProfileMCPNone)
	}
	return profile, nil
}

func setProfileKey(p *Profile, key, val string) (err error) {
	switch key {
	case "system_prompt":
		p.SystemPrompt, err = parseTOMLString(val)
		if err == nil && p.SystemPrompt == "" {
			err = errors.New("must not be empty")
		}
	case "tools":
		p.Tools, err = parseProfileList(val)
	case "disallowed_tools":
		p.DisallowedTools, err = parseProfileList(val)
	case "setting_sources":
		p.SettingSources, err = parseProfileList(val)
	case "skills":
		p.Skills, err = strconv.ParseBool(val)
	case "mcp":
		p.MCP, err = parseTOMLString(val)
		if err == nil && p.MCP != ProfileMCPNone {
			err = fmt.Errorf("unsupported value %q; the only value is %q", p.MCP, ProfileMCPNone)
		}
	default:
		err = errors.New("unknown key")
	}
	return err
}

func parseProfileList(val string) ([]string, error) {
	list, err := parseTOMLStringArray(val)
	if err == nil && list == nil {
		list = []string{}
	}
	return list, err
}
