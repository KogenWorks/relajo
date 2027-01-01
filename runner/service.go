package runner

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

const (
	ServiceLabel    = "dev.kogen.relajo"
	oldServiceLabel = "com.kogenworks.relajo"
	systemdUnitName = "relajo.service"
	goosDarwin      = "darwin"
	goosLinux       = "linux"
)

type ServiceSpec struct {
	GOOS   string
	Home   string
	RelBin string
	DBPath string
	Path   string
	UID    int
}

func (s ServiceSpec) arguments() []string {
	if s.DBPath != "" {
		return []string{s.RelBin, "--db", s.DBPath, "serve"}
	}
	return []string{s.RelBin, "serve"}
}

func (s ServiceSpec) DefinitionPath() (string, error) {
	switch s.GOOS {
	case goosDarwin:
		return filepath.Join(s.Home, "Library", "LaunchAgents", ServiceLabel+".plist"), nil
	case goosLinux:
		return filepath.Join(s.Home, ".config", "systemd", "user", systemdUnitName), nil
	default:
		return "", fmt.Errorf("background service is not supported on %s; use --no-service", s.GOOS)
	}
}

func (s ServiceSpec) OldDefinitionPath() (string, error) {
	if s.GOOS != goosDarwin {
		return "", nil
	}
	path := filepath.Join(s.Home, "Library", "LaunchAgents", oldServiceLabel+".plist")
	_, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return path, nil
}

func (s ServiceSpec) RemoveOldDefinition() error {
	path, err := s.OldDefinitionPath()
	if err != nil || path == "" {
		return err
	}
	return os.Remove(path)
}

func (s ServiceSpec) Summary() string {
	kind := "systemd user unit with Restart=always"
	if s.GOOS == goosDarwin {
		kind = "launchd agent with KeepAlive"
	}
	return fmt.Sprintf("%s running %q", kind, strings.Join(s.arguments(), " "))
}

func (s ServiceSpec) Plan() (*ConfigChange, error) {
	path, err := s.DefinitionPath()
	if err != nil {
		return nil, err
	}
	change, err := readConfigChange(path, sharedFileMode)
	if err != nil {
		return nil, err
	}
	if s.GOOS == goosDarwin {
		change.content, err = s.launchdPlist()
		if err != nil {
			return nil, err
		}
	} else {
		change.content = s.systemdUnit()
	}
	if change.existed && bytes.Equal(change.previous, change.content) {
		return nil, nil
	}
	return &change, nil
}

func (s ServiceSpec) launchdPlist() ([]byte, error) {
	var out bytes.Buffer
	var escapeErr error
	text := func(value string) string {
		var escaped bytes.Buffer
		if err := xml.EscapeText(&escaped, []byte(value)); err != nil {
			escapeErr = err
		}
		return "<string>" + escaped.String() + "</string>"
	}
	out.WriteString(xml.Header)
	out.WriteString(`<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">` + "\n")
	out.WriteString("<plist version=\"1.0\">\n<dict>\n")
	fmt.Fprintf(&out, "\t<key>Label</key>\n\t%s\n", text(ServiceLabel))
	out.WriteString("\t<key>ProgramArguments</key>\n\t<array>\n")
	for _, argument := range s.arguments() {
		fmt.Fprintf(&out, "\t\t%s\n", text(argument))
	}
	out.WriteString("\t</array>\n")
	fmt.Fprintf(&out, "\t<key>EnvironmentVariables</key>\n\t<dict>\n\t\t<key>PATH</key>\n\t\t%s\n\t</dict>\n", text(s.Path))
	out.WriteString("\t<key>RunAtLoad</key>\n\t<true/>\n\t<key>KeepAlive</key>\n\t<true/>\n")
	logPath := filepath.Join(s.Home, "Library", "Logs", "relajo.log")
	fmt.Fprintf(&out, "\t<key>StandardOutPath</key>\n\t%s\n\t<key>StandardErrorPath</key>\n\t%s\n", text(logPath), text(logPath))
	out.WriteString("</dict>\n</plist>\n")
	return out.Bytes(), escapeErr
}

func (s ServiceSpec) systemdUnit() []byte {
	quote := func(value string) string {
		return strconv.Quote(strings.ReplaceAll(value, "%", "%%"))
	}
	var command []string
	for _, argument := range s.arguments() {
		command = append(command, quote(strings.ReplaceAll(argument, "$", "$$")))
	}
	return []byte(fmt.Sprintf("[Unit]\nDescription=Relajo job executor\n\n[Service]\nExecStart=%s\nEnvironment=%s\nRestart=always\nRestartSec=2\n\n[Install]\nWantedBy=default.target\n",
		strings.Join(command, " "), quote("PATH="+s.Path)))
}

func (s ServiceSpec) Activate(ctx context.Context, commands CommandRunner, changed bool) (warnings []string, err error) {
	run := func(name string, args ...string) error {
		if _, err := commands.Run(ctx, name, args...); err != nil {
			return fmt.Errorf("%s %s: %w", name, strings.Join(args, " "), err)
		}
		return nil
	}
	path, err := s.DefinitionPath()
	if err != nil {
		return nil, err
	}
	if s.GOOS == goosDarwin {
		domain := "gui/" + strconv.Itoa(s.UID)
		oldDefinition, err := s.OldDefinitionPath()
		if err != nil {
			return nil, err
		}
		if oldDefinition != "" {
			oldService := domain + "/" + oldServiceLabel
			if run("launchctl", "print", oldService) == nil {
				if err := run("launchctl", "bootout", oldService); err != nil {
					return nil, err
				}
			}
			if err := s.RemoveOldDefinition(); err != nil {
				return nil, err
			}
		}
		service := domain + "/" + ServiceLabel
		if run("launchctl", "print", service) == nil {
			if !changed {
				return nil, nil
			}
			if err := run("launchctl", "bootout", service); err != nil {
				return nil, err
			}
		}
		return nil, run("launchctl", "bootstrap", domain, path)
	}
	steps := [][]string{{"--user", "daemon-reload"}, {"--user", "enable", "--now", systemdUnitName}}
	if changed {
		steps = append(steps, []string{"--user", "restart", systemdUnitName})
	}
	for _, step := range steps {
		if err := run("systemctl", step...); err != nil {
			return nil, err
		}
	}
	if err := run("loginctl", "enable-linger"); err != nil {
		warnings = append(warnings, "the service stops at logout because lingering is off: "+err.Error())
	}
	return warnings, nil
}
