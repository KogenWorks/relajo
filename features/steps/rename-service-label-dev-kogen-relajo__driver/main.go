package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(args []string) (err error) {
	executable, err := os.Executable()
	if err != nil {
		return err
	}
	state := filepath.Dir(executable)
	log, err := os.OpenFile(filepath.Join(state, "calls"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, log.Close()) }()
	if _, err := fmt.Fprintln(log, strings.Join(args, " ")); err != nil {
		return err
	}
	if len(args) == 0 || (args[0] != "print" && args[0] != "bootout") {
		return nil
	}
	marker := filepath.Join(state, "loaded")
	label, err := os.ReadFile(marker)
	if errors.Is(err, fs.ErrNotExist) {
		return errors.New("no service is loaded")
	}
	if err != nil {
		return err
	}
	if !strings.Contains(strings.Join(args[1:], " "), string(label)) {
		return errors.New("service is not loaded")
	}
	if args[0] == "bootout" {
		return os.Remove(marker)
	}
	return nil
}
