package main

import (
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const (
	developmentIdentityLine = `  1) AAAA "Apple Development: dev@example.com (ZZZZZ99999)"`
	developerIDIdentityLine = `  2) BBBB "Developer ID Application: Example Corp (ABCDE12345)"`
)

func writeStubTool(t *testing.T, dir, name, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
}

func stubSigningTools(t *testing.T, codesignExit string, identityLines ...string) (tools, log string) {
	t.Helper()
	tools = t.TempDir()
	log = filepath.Join(tools, "codesign.log")
	writeStubTool(t, tools, "security", "printf '%s\\n' '"+strings.Join(identityLines, "' '")+"'")
	writeStubTool(t, tools, "codesign", `echo "$*" >> '`+log+"'\nexit "+codesignExit)
	return tools, log
}

func codesignCalls(t *testing.T, log string) string {
	t.Helper()
	calls, err := os.ReadFile(log)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		t.Fatal(err)
	}
	return string(calls)
}

func TestSignRel(t *testing.T) {
	cases := []struct {
		name            string
		targetOS        string
		explicit        string
		identities      []string
		withoutSecurity bool
		want            string
	}{
		{name: "developer id", targetOS: "darwin", identities: []string{developmentIdentityLine, developerIDIdentityLine}, want: "--force --sign BBBB --identifier dev.kogen.relajo built/rel\n"},
		{name: "explicit", targetOS: "darwin", explicit: "Example Signer", identities: []string{developerIDIdentityLine}, want: "--force --sign Example Signer --identifier dev.kogen.relajo built/rel\n"},
		{name: "apple development only", targetOS: "darwin", identities: []string{developmentIdentityLine}},
		{name: "no certificate", targetOS: "darwin", identities: []string{"     0 valid identities found"}},
		{name: "no security command", targetOS: "darwin", withoutSecurity: true},
		{name: "linux", targetOS: "linux", explicit: "Example Signer", identities: []string{developerIDIdentityLine}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tools, log := stubSigningTools(t, "0", tc.identities...)
			path := tools + string(os.PathListSeparator) + os.Getenv("PATH")
			if tc.withoutSecurity {
				if err := os.Remove(filepath.Join(tools, "security")); err != nil {
					t.Fatal(err)
				}
				path = tools
			}
			cmd := exec.Command("/bin/sh", "../../scripts/sign-rel.sh", "built/rel", tc.targetOS)
			cmd.Env = append(os.Environ(), "PATH="+path, "RELAJO_CODESIGN_IDENTITY="+tc.explicit)
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("sign-rel.sh: %v\n%s", err, out)
			}
			if got := codesignCalls(t, log); got != tc.want {
				t.Fatalf("codesign calls: got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestInstallScript(t *testing.T) {
	cases := []struct {
		name         string
		codesignExit string
		wantReplaced bool
	}{
		{name: "replaces with a new file", codesignExit: "0", wantReplaced: true},
		{name: "keeps the old file when signing fails", codesignExit: "1"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tools, log := stubSigningTools(t, tc.codesignExit, developerIDIdentityLine)
			bin := t.TempDir()
			installed := filepath.Join(bin, "rel")
			kept := filepath.Join(t.TempDir(), "previous-rel")
			if err := os.WriteFile(installed, []byte("earlier"), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.Link(installed, kept); err != nil {
				t.Fatal(err)
			}
			cmd := exec.Command("sh", "../../scripts/install.sh")
			cmd.Env = append(os.Environ(), "PATH="+tools+string(os.PathListSeparator)+os.Getenv("PATH"), "GOBIN="+bin, "GOOS=darwin", "RELAJO_CODESIGN_IDENTITY=")
			out, err := cmd.CombinedOutput()
			if (err == nil) != tc.wantReplaced {
				t.Fatalf("install.sh: got error %v, want success %t\n%s", err, tc.wantReplaced, out)
			}
			if codesignCalls(t, log) == "" {
				t.Fatalf("codesign calls: got none, want one\n%s", out)
			}
			previous, err := os.ReadFile(kept)
			if err != nil || string(previous) != "earlier" {
				t.Fatalf("earlier file: got %d bytes, error %v, want it untouched", len(previous), err)
			}
			before, err := os.Stat(kept)
			if err != nil {
				t.Fatal(err)
			}
			after, err := os.Stat(installed)
			if err != nil {
				t.Fatal(err)
			}
			if got := !os.SameFile(before, after); got != tc.wantReplaced {
				t.Fatalf("replaced: got %t, want %t", got, tc.wantReplaced)
			}
			entries, err := os.ReadDir(bin)
			if err != nil {
				t.Fatal(err)
			}
			if len(entries) != 1 {
				t.Fatalf("destination entries: got %v, want only rel", entries)
			}
		})
	}
}
