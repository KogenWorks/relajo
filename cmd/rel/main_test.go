package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestRun(t *testing.T) {
	var out bytes.Buffer
	if code := run(nil, &out, &out); code != 0 || !strings.Contains(out.String(), "rel") {
		t.Fatalf("run() = %d, output %q", code, out.String())
	}
	if code := run([]string{"unknown"}, &out, &out); code == 0 {
		t.Fatal("run(unknown) = 0, want failure")
	}
}
