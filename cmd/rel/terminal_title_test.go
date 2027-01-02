package main

import (
	"bytes"
	"testing"
)

func TestTerminalTitle(t *testing.T) {
	cases := []struct {
		name      string
		alias     string
		sessionID string
		host      string
		want      string
	}{
		{name: "alias", alias: "outreach", sessionID: "0123456789ab", host: "mini", want: "\x1b]2;outreach · claude (mini)\x07"},
		{name: "short id", sessionID: "0123456789ab", host: "mini", want: "\x1b]2;01234567 · claude (mini)\x07"},
		{name: "no id", host: "mini", want: "\x1b]2;new · claude (mini)\x07"},
		{name: "control characters", sessionID: "ab\x1b\x07\u009ccd", host: "mi\nni", want: "\x1b]2;abcd · claude (mini)\x07"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := terminalTitle(tc.alias, tc.sessionID, "claude", tc.host); got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestWriteTerminalTitleSkipsNonTerminal(t *testing.T) {
	var out bytes.Buffer
	if err := writeTerminalTitle(&out, "outreach", "", "claude", ""); err != nil {
		t.Fatal(err)
	}
	if out.Len() != 0 {
		t.Errorf("got %q, want no output", out.String())
	}
}
