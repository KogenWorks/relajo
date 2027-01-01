package main

import (
	"bufio"
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"sync/atomic"
	"time"

	"github.com/KogenWorks/relajo/runner"
)

const (
	samples = 21
	batches = 3
)

type result struct {
	MedianMS   float64 `json:"median_ms"`
	Statements int64   `json:"statements"`
	Output     string  `json:"output"`
}

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(args []string) error {
	var out result
	var err error
	switch args[0] {
	case "count":
		out, err = count(args[1])
	case "time-cli":
		out, err = timeCLI(args[1], args[2], args[3])
	case "time-mcp":
		out, err = timeMCP(args[1], args[2], args[3])
	default:
		err = fmt.Errorf("unknown mode %q", args[0])
	}
	if err != nil {
		return err
	}
	return json.NewEncoder(os.Stdout).Encode(out)
}

func measure(budget string, call func() (string, error)) (result, error) {
	limit, err := strconv.ParseFloat(budget, 64)
	if err != nil {
		return result{}, err
	}
	var best result
	for batch := range batches {
		if _, err := call(); err != nil {
			return result{}, err
		}
		var output string
		times := make([]float64, samples)
		for i := range times {
			started := time.Now()
			output, err = call()
			if err != nil {
				return result{}, err
			}
			times[i] = float64(time.Since(started).Microseconds()) / 1000
		}
		slices.Sort(times)
		if median := times[samples/2]; batch == 0 || median < best.MedianMS {
			best = result{MedianMS: median, Output: output}
		}
		if best.MedianMS < limit {
			break
		}
	}
	return best, nil
}

func timeCLI(rel, db, budget string) (result, error) {
	return measure(budget, func() (string, error) {
		out, err := exec.Command(rel, "--db", db, "fleet").Output()
		return string(out), err
	})
}

func timeMCP(rel, db, budget string) (out result, err error) {
	server := exec.Command(rel, "--db", db, "mcp")
	server.Stderr = io.Discard
	in, err := server.StdinPipe()
	if err != nil {
		return result{}, err
	}
	stdout, err := server.StdoutPipe()
	if err != nil {
		return result{}, err
	}
	if err := server.Start(); err != nil {
		return result{}, err
	}
	defer func() { err = errors.Join(err, in.Close(), server.Wait()) }()
	replies := bufio.NewReader(stdout)
	return measure(budget, func() (string, error) {
		request := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"relajo_fleet","arguments":{}}}` + "\n"
		if _, err := io.WriteString(in, request); err != nil {
			return "", err
		}
		line, err := replies.ReadBytes('\n')
		if err != nil {
			return "", err
		}
		var reply struct {
			Result struct {
				IsError bool `json:"isError"`
				Content []struct {
					Text string `json:"text"`
				} `json:"content"`
			} `json:"result"`
		}
		if err := json.Unmarshal(line, &reply); err != nil {
			return "", err
		}
		if reply.Result.IsError || len(reply.Result.Content) == 0 {
			return "", fmt.Errorf("got %s, want a fleet result", line)
		}
		return reply.Result.Content[0].Text, nil
	})
}

type countingConnector struct {
	inner      driver.Driver
	dsn        string
	statements *atomic.Int64
}

func (c countingConnector) Connect(context.Context) (driver.Conn, error) {
	conn, err := c.inner.Open(c.dsn)
	if err != nil {
		return nil, err
	}
	return countingConn{Conn: conn, statements: c.statements}, nil
}

func (c countingConnector) Driver() driver.Driver { return c.inner }

type countingConn struct {
	driver.Conn
	statements *atomic.Int64
}

func (c countingConn) Prepare(query string) (driver.Stmt, error) {
	stmt, err := c.Conn.Prepare(query)
	if err != nil {
		return nil, err
	}
	return countingStmt{Stmt: stmt, statements: c.statements}, nil
}

type countingStmt struct {
	driver.Stmt
	statements *atomic.Int64
}

func (s countingStmt) QueryContext(ctx context.Context, args []driver.NamedValue) (driver.Rows, error) {
	s.statements.Add(1)
	inner, ok := s.Stmt.(driver.StmtQueryContext)
	if !ok {
		return nil, errors.New("statement cannot query")
	}
	return inner.QueryContext(ctx, args)
}

func (s countingStmt) ExecContext(ctx context.Context, args []driver.NamedValue) (driver.Result, error) {
	s.statements.Add(1)
	inner, ok := s.Stmt.(driver.StmtExecContext)
	if !ok {
		return nil, errors.New("statement cannot execute")
	}
	return inner.ExecContext(ctx, args)
}

func count(path string) (out result, err error) {
	store, err := runner.OpenStore(path)
	if err != nil {
		return result{}, err
	}
	defer func() { err = errors.Join(err, store.Close()) }()
	statements := &atomic.Int64{}
	counted := sql.OpenDB(countingConnector{
		inner:      store.DB.Driver(),
		dsn:        "file:" + path + "?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)",
		statements: statements,
	})
	if err := store.DB.Close(); err != nil {
		return result{}, err
	}
	store.DB = counted
	snapshot, err := runner.FleetQuery{Store: store}.Snapshot(context.Background())
	if err != nil {
		return result{}, err
	}
	return result{Statements: statements.Load(), Output: snapshot.Text()}, nil
}
