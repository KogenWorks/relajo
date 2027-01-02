package runner

import (
	"bufio"
	"cmp"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

const (
	DefaultWarnDepth               = 1
	DefaultWarmAfterMinutes        = 55
	DefaultCacheTTLMinutes         = 60
	DefaultImplicitCacheTTLMinutes = 5
	DefaultExplicitCacheTTLMinutes = 60
	DefaultCacheMaxTokens          = int64(150000)
	DefaultSummarizeDeltaBytes     = int64(32 * 1024)
	DefaultSummarizeIdleMinutes    = 15
	DefaultCommitmentDeltaBytes    = int64(32 * 1024)
	DefaultEffort                  = "low"
	DefaultWorkerTools             = "Bash,Read,Edit,Write"
	DefaultWorkerSystemPrompt      = "You are a coding worker.\nUse only Bash, Read, Edit, and Write tools.\nFinish the assigned task and report the result clearly and concisely."
	DefaultSpoolBytes              = 1024 * 1024
	DefaultMinRemaining            = 0.2
	DefaultEventRetentionDays      = 30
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
	Name        string
	Harness     string
	Model       string
	Effort      string
	Capability  string
	Description string
	Candidates  []Candidate
}

type Candidate struct {
	Harness    string
	Model      string
	Effort     string
	Capability string
}

type HostConfig struct {
	Name             string
	SSH              string
	Capabilities     []string
	CapabilityLimits map[string]int
}

type AccountConfig struct {
	Name         string
	Harness      string
	Home         string
	MeterCommand string
	Env          []string
	EnvCommand   string
	Disabled     bool
}

type CacheTTLConfig struct {
	ImplicitMinutes int
	ExplicitMinutes int
}

type Config struct {
	Path                       string
	DB                         string
	AllowBypass                bool
	WarnDepth                  int
	WarmAfterMinutes           int
	SpoolBytes                 int64
	MinRemaining               float64
	HasMinRemaining            bool
	MinFreeDiskBytes           int64
	MinFreeMemoryBytes         int64
	MaxLocalModelMemoryBytes   int64
	CacheMaxTokens             int64
	SummarizeDeltaBytes        int64
	SummarizeIdleMinutes       int
	SummarizerCommand          string
	CommitmentDeltaBytes       int64
	CommitmentExtractorCommand string
	EventRetentionDays         int
	StandingOrdersPointers     []string
	Prefer                     []string
	Tiers                      map[string]Tier
	Profiles                   map[string]Profile
	Hosts                      map[string]HostConfig
	Accounts                   map[string]AccountConfig
	CacheTTLs                  map[string]CacheTTLConfig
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

func DefaultSpoolDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".local", "share", "relajo", "spool"), nil
}

func LoadConfig(path string) (Config, error) {
	cfg := Config{
		Path:                 path,
		WarnDepth:            DefaultWarnDepth,
		WarmAfterMinutes:     DefaultWarmAfterMinutes,
		SpoolBytes:           DefaultSpoolBytes,
		MinRemaining:         DefaultMinRemaining,
		CacheMaxTokens:       DefaultCacheMaxTokens,
		SummarizeDeltaBytes:  DefaultSummarizeDeltaBytes,
		SummarizeIdleMinutes: DefaultSummarizeIdleMinutes,
		CommitmentDeltaBytes: DefaultCommitmentDeltaBytes,
		EventRetentionDays:   DefaultEventRetentionDays,
		Tiers:                map[string]Tier{},
		Profiles:             map[string]Profile{},
		Hosts:                map[string]HostConfig{},
		Accounts:             map[string]AccountConfig{},
		CacheTTLs:            map[string]CacheTTLConfig{},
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
	candidateTier := ""
	scanner := bufio.NewScanner(strings.NewReader(content))
	lineNum := 0
	for scanner.Scan() {
		lineNum++
		line := stripTOMLComment(scanner.Text())
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if tierName, ok := candidatesTableTier(line); ok {
			if tierName == "" {
				return cfg, fmt.Errorf("%s:%d: empty tier name", cfg.Path, lineNum)
			}
			t := cfg.Tiers[tierName]
			t.Name = tierName
			t.Candidates = append(t.Candidates, Candidate{})
			cfg.Tiers[tierName] = t
			section, candidateTier = "", tierName
			continue
		}
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			candidateTier = ""
			section = strings.TrimSpace(line[1 : len(line)-1])
			if strings.HasPrefix(section, "tiers.") {
				tierName := strings.TrimSpace(strings.TrimPrefix(section, "tiers."))
				if tierName == "" {
					return cfg, fmt.Errorf("%s:%d: empty tier name", cfg.Path, lineNum)
				}
				t := cfg.Tiers[tierName]
				t.Name = tierName
				cfg.Tiers[tierName] = t
			} else if strings.HasPrefix(section, "profiles.") {
				profileName := strings.TrimSpace(strings.TrimPrefix(section, "profiles."))
				if profileName == "" {
					return cfg, fmt.Errorf("%s:%d: empty profile name", cfg.Path, lineNum)
				}
				if cfg.Profiles == nil {
					cfg.Profiles = map[string]Profile{}
				}
				profile := cfg.Profiles[profileName]
				profile.Name = profileName
				cfg.Profiles[profileName] = profile
			} else if strings.HasPrefix(section, "hosts.") {
				hostPart := strings.TrimSpace(strings.TrimPrefix(section, "hosts."))
				if hostName, sub, hasSub := strings.Cut(hostPart, "."); hasSub && sub == "limits" {
					hostName = strings.TrimSpace(hostName)
					if hostName == "" {
						return cfg, fmt.Errorf("%s:%d: empty host name", cfg.Path, lineNum)
					}
					if cfg.Hosts == nil {
						cfg.Hosts = map[string]HostConfig{}
					}
					h := cfg.Hosts[hostName]
					h.Name = hostName
					if h.CapabilityLimits == nil {
						h.CapabilityLimits = map[string]int{}
					}
					cfg.Hosts[hostName] = h
				} else {
					if hostPart == "" {
						return cfg, fmt.Errorf("%s:%d: empty host name", cfg.Path, lineNum)
					}
					if cfg.Hosts == nil {
						cfg.Hosts = map[string]HostConfig{}
					}
					h := cfg.Hosts[hostPart]
					h.Name = hostPart
					cfg.Hosts[hostPart] = h
				}
			} else if strings.HasPrefix(section, "accounts.") {
				acctName, _ := accountSection(section)
				if acctName == "" {
					return cfg, fmt.Errorf("%s:%d: empty account name", cfg.Path, lineNum)
				}
				if cfg.Accounts == nil {
					cfg.Accounts = map[string]AccountConfig{}
				}
				a := cfg.Accounts[acctName]
				a.Name = acctName
				cfg.Accounts[acctName] = a
			} else if strings.HasPrefix(section, "cache_ttls.") {
				provider := strings.ToLower(strings.TrimSpace(strings.TrimPrefix(section, "cache_ttls.")))
				if provider == "" {
					return cfg, fmt.Errorf("%s:%d: empty cache_ttls provider name", cfg.Path, lineNum)
				}
				if cfg.CacheTTLs == nil {
					cfg.CacheTTLs = map[string]CacheTTLConfig{}
				}
				if _, exists := cfg.CacheTTLs[provider]; !exists {
					cfg.CacheTTLs[provider] = CacheTTLConfig{}
				}
			}
			continue
		}
		eq := strings.IndexByte(line, '=')
		if eq < 0 {
			return cfg, fmt.Errorf("%s:%d: expected key = value", cfg.Path, lineNum)
		}
		key := strings.TrimSpace(line[:eq])
		val := strings.TrimSpace(line[eq+1:])
		if candidateTier != "" {
			candidates := cfg.Tiers[candidateTier].Candidates
			if err := setCandidateKey(&candidates[len(candidates)-1], key, val); err != nil {
				return cfg, fmt.Errorf("%s:%d: tiers.%s.candidates.%s: %w", cfg.Path, lineNum, candidateTier, key, err)
			}
		} else if section == "" {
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
			case "spool_bytes":
				n, err := strconv.ParseInt(val, 10, 64)
				if err != nil {
					return cfg, fmt.Errorf("%s:%d: spool_bytes: %w", cfg.Path, lineNum, err)
				}
				if n <= 0 {
					return cfg, fmt.Errorf("%s:%d: spool_bytes must be positive, got %d", cfg.Path, lineNum, n)
				}
				cfg.SpoolBytes = n
			case "min_remaining":
				v, err := strconv.ParseFloat(val, 64)
				if err != nil {
					return cfg, fmt.Errorf("%s:%d: min_remaining: %w", cfg.Path, lineNum, err)
				}
				if v < 0 || v > 1 {
					return cfg, fmt.Errorf("%s:%d: min_remaining must be between 0 and 1, got %v", cfg.Path, lineNum, v)
				}
				cfg.MinRemaining = v
				cfg.HasMinRemaining = true
			case "min_free_disk_bytes":
				n, err := strconv.ParseInt(val, 10, 64)
				if err != nil {
					return cfg, fmt.Errorf("%s:%d: min_free_disk_bytes: %w", cfg.Path, lineNum, err)
				}
				if n < 0 {
					return cfg, fmt.Errorf("%s:%d: min_free_disk_bytes must be non-negative, got %d", cfg.Path, lineNum, n)
				}
				cfg.MinFreeDiskBytes = n
			case "min_free_memory_bytes":
				n, err := strconv.ParseInt(val, 10, 64)
				if err != nil {
					return cfg, fmt.Errorf("%s:%d: min_free_memory_bytes: %w", cfg.Path, lineNum, err)
				}
				if n < 0 {
					return cfg, fmt.Errorf("%s:%d: min_free_memory_bytes must be non-negative, got %d", cfg.Path, lineNum, n)
				}
				cfg.MinFreeMemoryBytes = n
			case "max_local_model_memory_bytes":
				n, err := strconv.ParseInt(val, 10, 64)
				if err != nil {
					return cfg, fmt.Errorf("%s:%d: max_local_model_memory_bytes: %w", cfg.Path, lineNum, err)
				}
				if n < 0 {
					return cfg, fmt.Errorf("%s:%d: max_local_model_memory_bytes must be non-negative, got %d", cfg.Path, lineNum, n)
				}
				cfg.MaxLocalModelMemoryBytes = n
			case "cache_max_tokens":
				n, err := strconv.ParseInt(val, 10, 64)
				if err != nil {
					return cfg, fmt.Errorf("%s:%d: cache_max_tokens: %w", cfg.Path, lineNum, err)
				}
				if n < 0 {
					return cfg, fmt.Errorf("%s:%d: cache_max_tokens must be non-negative, got %d", cfg.Path, lineNum, n)
				}
				cfg.CacheMaxTokens = n
			case "summarize_delta_bytes":
				n, err := strconv.ParseInt(val, 10, 64)
				if err != nil {
					return cfg, fmt.Errorf("%s:%d: summarize_delta_bytes: %w", cfg.Path, lineNum, err)
				}
				if n <= 0 {
					return cfg, fmt.Errorf("%s:%d: summarize_delta_bytes must be positive, got %d", cfg.Path, lineNum, n)
				}
				cfg.SummarizeDeltaBytes = n
			case "summarize_idle_minutes":
				n, err := strconv.Atoi(val)
				if err != nil {
					return cfg, fmt.Errorf("%s:%d: summarize_idle_minutes: %w", cfg.Path, lineNum, err)
				}
				if n <= 0 {
					return cfg, fmt.Errorf("%s:%d: summarize_idle_minutes must be positive, got %d", cfg.Path, lineNum, n)
				}
				cfg.SummarizeIdleMinutes = n
			case "summarizer_command":
				s, err := parseTOMLString(val)
				if err != nil {
					return cfg, fmt.Errorf("%s:%d: summarizer_command: %w", cfg.Path, lineNum, err)
				}
				cfg.SummarizerCommand = s
			case "commitment_delta_bytes":
				n, err := strconv.ParseInt(val, 10, 64)
				if err != nil {
					return cfg, fmt.Errorf("%s:%d: commitment_delta_bytes: %w", cfg.Path, lineNum, err)
				}
				if n <= 0 {
					return cfg, fmt.Errorf("%s:%d: commitment_delta_bytes must be positive, got %d", cfg.Path, lineNum, n)
				}
				cfg.CommitmentDeltaBytes = n
			case "commitment_extractor_command":
				s, err := parseTOMLString(val)
				if err != nil {
					return cfg, fmt.Errorf("%s:%d: commitment_extractor_command: %w", cfg.Path, lineNum, err)
				}
				cfg.CommitmentExtractorCommand = s
			case "event_retention_days":
				n, err := strconv.Atoi(val)
				if err != nil {
					return cfg, fmt.Errorf("%s:%d: event_retention_days: %w", cfg.Path, lineNum, err)
				}
				if n <= 0 {
					return cfg, fmt.Errorf("%s:%d: event_retention_days must be positive, got %d", cfg.Path, lineNum, n)
				}
				cfg.EventRetentionDays = n
			case "standing_orders_pointers":
				ptrs, err := parseTOMLStringArray(val)
				if err != nil {
					return cfg, fmt.Errorf("%s:%d: standing_orders_pointers: %w", cfg.Path, lineNum, err)
				}
				cfg.StandingOrdersPointers = ptrs
			case "prefer":
				names, err := parseTOMLStringArray(val)
				if err != nil {
					return cfg, fmt.Errorf("%s:%d: prefer: %w", cfg.Path, lineNum, err)
				}
				cfg.Prefer = names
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
			case "description":
				t.Description = s
			}
			cfg.Tiers[tierName] = t
		} else if strings.HasPrefix(section, "profiles.") {
			profileName := strings.TrimSpace(strings.TrimPrefix(section, "profiles."))
			profile := cfg.Profiles[profileName]
			if err := setProfileKey(&profile, key, val); err != nil {
				return cfg, fmt.Errorf("%s:%d: %s.%s: %w", cfg.Path, lineNum, section, key, err)
			}
			cfg.Profiles[profileName] = profile
		} else if strings.HasPrefix(section, "hosts.") {
			hostPart := strings.TrimSpace(strings.TrimPrefix(section, "hosts."))
			if cfg.Hosts == nil {
				cfg.Hosts = map[string]HostConfig{}
			}
			if hostName, sub, hasSub := strings.Cut(hostPart, "."); hasSub && sub == "limits" {
				hostName = strings.TrimSpace(hostName)
				h := cfg.Hosts[hostName]
				h.Name = hostName
				if h.CapabilityLimits == nil {
					h.CapabilityLimits = map[string]int{}
				}
				limit, err := strconv.Atoi(val)
				if err != nil {
					return cfg, fmt.Errorf("%s:%d: %s.%s: %w", cfg.Path, lineNum, section, key, err)
				}
				if limit < 1 {
					return cfg, fmt.Errorf("%s:%d: %s.%s must be at least 1, got %d", cfg.Path, lineNum, section, key, limit)
				}
				h.CapabilityLimits[key] = limit
				cfg.Hosts[hostName] = h
				continue
			}
			h := cfg.Hosts[hostPart]
			h.Name = hostPart
			switch key {
			case "ssh":
				s, err := parseTOMLString(val)
				if err != nil {
					return cfg, fmt.Errorf("%s:%d: %s.ssh: %w", cfg.Path, lineNum, section, err)
				}
				h.SSH = s
			case "capabilities":
				caps, err := parseTOMLStringArray(val)
				if err != nil {
					return cfg, fmt.Errorf("%s:%d: %s.capabilities: %w", cfg.Path, lineNum, section, err)
				}
				h.Capabilities = caps
			}
			cfg.Hosts[hostPart] = h
		} else if strings.HasPrefix(section, "accounts.") {
			acctName, isEnvTable := accountSection(section)
			if cfg.Accounts == nil {
				cfg.Accounts = map[string]AccountConfig{}
			}
			a := cfg.Accounts[acctName]
			a.Name = acctName
			if !isEnvTable && key == "disabled" {
				b, err := strconv.ParseBool(val)
				if err != nil {
					return cfg, fmt.Errorf("%s:%d: %s.%s: %w", cfg.Path, lineNum, section, key, err)
				}
				a.Disabled = b
				cfg.Accounts[acctName] = a
				continue
			}
			s, err := parseTOMLString(val)
			if err != nil {
				return cfg, fmt.Errorf("%s:%d: %s.%s: %w", cfg.Path, lineNum, section, key, err)
			}
			if isEnvTable {
				a.Env = append(a.Env, key+"="+s)
				cfg.Accounts[acctName] = a
				continue
			}
			switch key {
			case "harness":
				if !ValidHarness(s) {
					return cfg, fmt.Errorf("%s:%d: %s.harness: unsupported harness %q", cfg.Path, lineNum, section, s)
				}
				a.Harness = s
			case "home":
				a.Home = expandHome(s)
			case "meter_command":
				a.MeterCommand = s
			case "env_command":
				a.EnvCommand = s
			}
			cfg.Accounts[acctName] = a
		} else if strings.HasPrefix(section, "cache_ttls.") {
			provider := strings.ToLower(strings.TrimSpace(strings.TrimPrefix(section, "cache_ttls.")))
			if cfg.CacheTTLs == nil {
				cfg.CacheTTLs = map[string]CacheTTLConfig{}
			}
			ttlCfg := cfg.CacheTTLs[provider]
			n, err := strconv.Atoi(val)
			if err != nil {
				return cfg, fmt.Errorf("%s:%d: %s.%s: %w", cfg.Path, lineNum, section, key, err)
			}
			if n <= 0 {
				return cfg, fmt.Errorf("%s:%d: %s.%s must be positive, got %d", cfg.Path, lineNum, section, key, n)
			}
			switch key {
			case "implicit_minutes":
				ttlCfg.ImplicitMinutes = n
			case "explicit_minutes":
				ttlCfg.ExplicitMinutes = n
			}
			cfg.CacheTTLs[provider] = ttlCfg
		}
	}
	if err := scanner.Err(); err != nil {
		return cfg, err
	}
	for name, t := range cfg.Tiers {
		if t.IsPool() {
			if err := completeCandidates(t); err != nil {
				return cfg, fmt.Errorf("%s: tiers.%s: %w", cfg.Path, name, err)
			}
			continue
		}
		if t.Capability == "" {
			t.Capability = t.Harness
			cfg.Tiers[name] = t
		}
	}
	agyCount := 0
	for name, a := range cfg.Accounts {
		if a.Harness == "" {
			return cfg, fmt.Errorf("%s: accounts.%s: harness is required", cfg.Path, name)
		}
		if a.Harness == HarnessAgy {
			agyCount++
			if agyCount > 1 {
				return cfg, fmt.Errorf("%s: agy supports only one account", cfg.Path)
			}
		}
	}
	return cfg, nil
}

func accountSection(section string) (string, bool) {
	name, isEnvTable := strings.CutSuffix(strings.TrimPrefix(section, "accounts."), ".env")
	return strings.TrimSpace(name), isEnvTable
}

func candidatesTableTier(line string) (string, bool) {
	table, opened := strings.CutPrefix(line, "[[")
	table, closed := strings.CutSuffix(table, "]]")
	table, isTier := strings.CutPrefix(strings.TrimSpace(table), "tiers.")
	table, isCandidates := strings.CutSuffix(table, ".candidates")
	return strings.TrimSpace(table), opened && closed && isTier && isCandidates
}

func setCandidateKey(c *Candidate, key, val string) error {
	s, err := parseTOMLString(val)
	if err != nil {
		return err
	}
	switch key {
	case "harness":
		c.Harness = s
	case "model":
		c.Model = s
	case "effort":
		c.Effort, err = ValidateEffort(s)
	case "capability":
		c.Capability = s
	}
	return err
}

func completeCandidates(t Tier) error {
	if t.Harness != "" || t.Model != "" || t.Effort != "" || t.Capability != "" {
		return errors.New("set harness, model, effort and capability either on the tier or in [[candidates]] entries, not both")
	}
	for i := range t.Candidates {
		c := &t.Candidates[i]
		if !ValidHarness(c.Harness) {
			return fmt.Errorf("candidate %d has invalid or missing harness %q", i+1, c.Harness)
		}
		if c.Model == "" {
			return fmt.Errorf("candidate %d: model is required", i+1)
		}
		c.Effort = cmp.Or(c.Effort, DefaultEffort)
		c.Capability = cmp.Or(c.Capability, c.Harness)
	}
	return nil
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

func parseTOMLStringArray(val string) ([]string, error) {
	val = strings.TrimSpace(val)
	if len(val) < 2 || val[0] != '[' || val[len(val)-1] != ']' {
		return nil, fmt.Errorf("expected string array, got %q", val)
	}
	inner := strings.TrimSpace(val[1 : len(val)-1])
	if inner == "" {
		return nil, nil
	}
	var out []string
	i := 0
	for i < len(inner) {
		for i < len(inner) && (inner[i] == ' ' || inner[i] == '\t') {
			i++
		}
		if i >= len(inner) {
			break
		}
		quote := inner[i]
		if quote != '"' && quote != '\'' {
			return nil, fmt.Errorf("expected quoted string in array, got %q", inner[i:])
		}
		start := i
		i++
		escaped := false
		closed := false
		for i < len(inner) {
			c := inner[i]
			if escaped {
				escaped = false
				i++
				continue
			}
			if quote == '"' && c == '\\' {
				escaped = true
				i++
				continue
			}
			if c == quote {
				i++
				closed = true
				break
			}
			i++
		}
		if !closed {
			return nil, fmt.Errorf("unterminated string in array: %q", inner[start:])
		}
		s, err := parseTOMLString(inner[start:i])
		if err != nil {
			return nil, err
		}
		out = append(out, s)
		for i < len(inner) && (inner[i] == ' ' || inner[i] == '\t') {
			i++
		}
		if i < len(inner) {
			if inner[i] != ',' {
				return nil, fmt.Errorf("expected comma in array, got %q", inner[i:])
			}
			i++
		}
	}
	return out, nil
}

func FindHostForCapability(cfg Config, capability string) (HostConfig, bool) {
	if capability == "" || len(cfg.Hosts) == 0 {
		return HostConfig{}, false
	}
	var matched []string
	for name, h := range cfg.Hosts {
		if h.SSH == "" {
			continue
		}
		for _, c := range h.Capabilities {
			if c == capability {
				matched = append(matched, name)
				break
			}
		}
	}
	if len(matched) == 0 {
		return HostConfig{}, false
	}
	sort.Strings(matched)
	h := cfg.Hosts[matched[0]]
	h.Name = matched[0]
	return h, true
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

func EffectiveMinRemaining(cfg Config) float64 {
	if cfg.HasMinRemaining {
		return cfg.MinRemaining
	}
	if cfg.MinRemaining > 0 {
		return cfg.MinRemaining
	}
	return DefaultMinRemaining
}

func DefaultHarnessHome(harness string) string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	switch harness {
	case HarnessClaude:
		return filepath.Join(home, ".claude")
	case HarnessCodex:
		return filepath.Join(home, ".codex")
	default:
		return ""
	}
}

func EffectiveAccountHome(acct AccountConfig) string {
	if acct.Home != "" {
		return acct.Home
	}
	return DefaultHarnessHome(acct.Harness)
}

func OrderedAccounts(cfg Config, harness string) []AccountConfig {
	all := map[string]AccountConfig{}
	byHarness := map[string]bool{}
	for name, a := range cfg.Accounts {
		if a.Name == "" {
			a.Name = name
		}
		if a.Harness == "" {
			continue
		}
		byHarness[a.Harness] = true
		if a.Disabled {
			continue
		}
		if harness != "" && a.Harness != harness {
			continue
		}
		all[a.Name] = a
	}
	harnesses := []string{HarnessClaude, HarnessCodex, HarnessAgy}
	if harness != "" {
		harnesses = []string{harness}
	}
	for _, h := range harnesses {
		if !byHarness[h] {
			acct := AccountConfig{
				Name:    h,
				Harness: h,
				Home:    DefaultHarnessHome(h),
			}
			all[acct.Name] = acct
		}
	}
	seen := map[string]bool{}
	var out []AccountConfig
	for _, name := range cfg.Prefer {
		a, ok := all[name]
		if !ok || seen[name] {
			continue
		}
		seen[name] = true
		out = append(out, a)
	}
	var rest []string
	for name := range all {
		if !seen[name] {
			rest = append(rest, name)
		}
	}
	sort.Strings(rest)
	for _, name := range rest {
		out = append(out, all[name])
	}
	return out
}
