package runner

import (
	"fmt"
	"os"
	"strings"
	"testing"
)

func unsetInheritedRelajoEnv() error {
	for _, entry := range os.Environ() {
		name, _, ok := strings.Cut(entry, "=")
		if !ok || !strings.HasPrefix(name, "RELAJO_") {
			continue
		}
		if err := os.Unsetenv(name); err != nil {
			return err
		}
	}
	return nil
}

func TestMain(m *testing.M) {
	if err := unsetInheritedRelajoEnv(); err != nil {
		fmt.Fprintf(os.Stderr, "unset inherited RELAJO_ env: %v\n", err)
		os.Exit(1)
	}
	os.Exit(m.Run())
}
