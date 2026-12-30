package runner

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

const (
	DefaultWarnDepth          = 1
	DefaultWarmAfterMinutes   = 55
	DefaultCacheTTLMinutes    = 60
	DefaultEffort             = "low"
	DefaultWorkerTools        = "Bash,Read,Edit,Write"
	DefaultWorkerSystemPrompt = "You are a coding worker.\nUse only Bash, Read, Edit, and Write tools.\nFinish the assigned task and report the result clearly and concisely."
)

func ValidateEffort(effort string) (string, error) {
	if effort == "" {
		return DefaultEffort, nil
	}
	switch effort {
	case "low", "medium", "high":
		return effort, nil
	case "xhigh", "max":
		return "", fmt.Errorf("effort %q is refused; allowed values are low, medium, high", effort)
	default:
		return "", fmt.Errorf("invalid effort %q; allowed values are low, medium, high", effort)
	}
}

type Tier struct {
	Name       string
	Harness    string
	Model      string
	Effort     string
	Capability string
}

type Config struct {
	Path             string
	DB               string
	AllowBypass      bool
	WarnDepth        int
	WarmAfterMinutes int
	Tiers            map[string]Tier
}

func DefaultConfigPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".config", "relajo", "config.toml"), nil
}

func DefaultDBPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".local", "share", "relajo", "relajo.db"), nil
}

func LoadConfig(path string) (Config, error) {
	cfg := Config{
		Path:             path,
		WarnDepth:        DefaultWarnDepth,
		WarmAfterMinutes: DefaultWarmAfterMinutes,
		Tiers:            map[string]Tier{},
	}
	if path == "" {
		p, err := DefaultConfigPath()
		if err != nil {
			return cfg, err
		}
		cfg.Path = p
	}
	data, err := os.ReadFile(cfg.Path)
	if err != nil {
		if os.IsNotExist(err) {
			return cfg, nil
		}
		return cfg, err
	}
	return parseConfigTOML(cfg, string(data))
}

func parseConfigTOML(cfg Config, content string) (Config, error) {
	section := ""
	scanner := bufio.NewScanner(strings.NewReader(content))
	lineNum := 0
	for scanner.Scan() {
		lineNum++
		line := stripTOMLComment(scanner.Text())
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			section = strings.TrimSpace(line[1 : len(line)-1])
			if strings.HasPrefix(section, "tiers.") {
				tierName := strings.TrimSpace(strings.TrimPrefix(section, "tiers."))
				if tierName == "" {
					return cfg, fmt.Errorf("%s:%d: empty tier name", cfg.Path, lineNum)
				}
				t := cfg.Tiers[tierName]
				t.Name = tierName
				cfg.Tiers[tierName] = t
			}
			continue
		}
		eq := strings.IndexByte(line, '=')
		if eq < 0 {
			return cfg, fmt.Errorf("%s:%d: expected key = value", cfg.Path, lineNum)
		}
		key := strings.TrimSpace(line[:eq])
		val := strings.TrimSpace(line[eq+1:])
		if section == "" {
			switch key {
			case "db":
				s, err := parseTOMLString(val)
				if err != nil {
					return cfg, fmt.Errorf("%s:%d: db: %w", cfg.Path, lineNum, err)
				}
				cfg.DB = expandHome(s)
			case "allow_bypass":
				b, err := strconv.ParseBool(val)
				if err != nil {
					return cfg, fmt.Errorf("%s:%d: allow_bypass: %w", cfg.Path, lineNum, err)
				}
				cfg.AllowBypass = b
			case "warn_depth":
				n, err := strconv.Atoi(val)
				if err != nil {
					return cfg, fmt.Errorf("%s:%d: warn_depth: %w", cfg.Path, lineNum, err)
				}
				cfg.WarnDepth = n
			case "warm_after_minutes":
				n, err := strconv.Atoi(val)
				if err != nil {
					return cfg, fmt.Errorf("%s:%d: warm_after_minutes: %w", cfg.Path, lineNum, err)
				}
				cfg.WarmAfterMinutes = n
			}
		} else if strings.HasPrefix(section, "tiers.") {
			tierName := strings.TrimSpace(strings.TrimPrefix(section, "tiers."))
			t := cfg.Tiers[tierName]
			t.Name = tierName
			s, err := parseTOMLString(val)
			if err != nil {
				return cfg, fmt.Errorf("%s:%d: %s.%s: %w", cfg.Path, lineNum, section, key, err)
			}
			switch key {
			case "harness":
				t.Harness = s
			case "model":
				t.Model = s
			case "effort":
				validated, err := ValidateEffort(s)
				if err != nil {
					return cfg, fmt.Errorf("%s:%d: %s.effort: %w", cfg.Path, lineNum, section, err)
				}
				t.Effort = validated
			case "capability":
				t.Capability = s
			}
			cfg.Tiers[tierName] = t
		}
	}
	if err := scanner.Err(); err != nil {
		return cfg, err
	}
	return cfg, nil
}

func stripTOMLComment(line string) string {
	inDouble := false
	inSingle := false
	escaped := false
	for i := 0; i < len(line); i++ {
		c := line[i]
		if escaped {
			escaped = false
			continue
		}
		if inDouble && c == '\\' {
			escaped = true
			continue
		}
		if c == '"' && !inSingle {
			inDouble = !inDouble
			continue
		}
		if c == '\'' && !inDouble {
			inSingle = !inSingle
			continue
		}
		if c == '#' && !inDouble && !inSingle {
			return line[:i]
		}
	}
	return line
}

func parseTOMLString(val string) (string, error) {
	if len(val) >= 2 && val[0] == '"' && val[len(val)-1] == '"' {
		return strconv.Unquote(val)
	}
	if len(val) >= 2 && val[0] == '\'' && val[len(val)-1] == '\'' {
		return val[1 : len(val)-1], nil
	}
	return "", fmt.Errorf("expected quoted string, got %q", val)
}

func expandHome(p string) string {
	if strings.HasPrefix(p, "~/") {
		home, err := os.UserHomeDir()
		if err == nil {
			return filepath.Join(home, p[2:])
		}
	}
	return p
}

func ResolveDBPath(flagPath string, cfg Config) (string, error) {
	if flagPath != "" {
		return expandHome(flagPath), nil
	}
	if cfg.DB != "" {
		return cfg.DB, nil
	}
	return DefaultDBPath()
}
