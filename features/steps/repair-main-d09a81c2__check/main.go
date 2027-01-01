package main

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"strconv"
	"time"
)

func evalDuration(expr ast.Expr) (time.Duration, bool) {
	switch e := expr.(type) {
	case *ast.ParenExpr:
		return evalDuration(e.X)
	case *ast.SelectorExpr:
		pkg, ok := e.X.(*ast.Ident)
		if !ok || pkg.Name != "time" {
			return 0, false
		}
		switch e.Sel.Name {
		case "Nanosecond":
			return time.Nanosecond, true
		case "Microsecond":
			return time.Microsecond, true
		case "Millisecond":
			return time.Millisecond, true
		case "Second":
			return time.Second, true
		case "Minute":
			return time.Minute, true
		case "Hour":
			return time.Hour, true
		default:
			return 0, false
		}
	case *ast.BinaryExpr:
		if e.Op != token.MUL {
			return 0, false
		}
		left, lok := evalDuration(e.X)
		right, rok := evalDuration(e.Y)
		if lok && rok {
			return left * right, true
		}
		return 0, false
	case *ast.BasicLit:
		if e.Kind != token.INT {
			return 0, false
		}
		n, err := strconv.ParseInt(e.Value, 10, 64)
		if err != nil {
			return 0, false
		}
		return time.Duration(n), true
	default:
		return 0, false
	}
}

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintf(os.Stderr, "usage: %s <path/to/mcp_concurrency_test.go>\n", os.Args[0])
		os.Exit(2)
	}
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, os.Args[1], nil, 0)
	if err != nil {
		fmt.Fprintf(os.Stderr, "parse %s: %v\n", os.Args[1], err)
		os.Exit(1)
	}

	var fn *ast.FuncDecl
	for _, decl := range file.Decls {
		candidate, ok := decl.(*ast.FuncDecl)
		if ok && candidate.Name.Name == "TestMCPServerToolCallTimeout" {
			fn = candidate
			break
		}
	}
	if fn == nil || fn.Body == nil {
		fmt.Fprintf(os.Stderr, "TestMCPServerToolCallTimeout not found in %s\n", os.Args[1])
		os.Exit(1)
	}

	found := false
	var got time.Duration
	ast.Inspect(fn.Body, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		ident, ok := call.Fun.(*ast.Ident)
		if !ok || ident.Name != "newConcurrentTestMCP" || len(call.Args) < 3 {
			return true
		}
		d, ok := evalDuration(call.Args[2])
		if !ok {
			fmt.Fprintf(os.Stderr, "unable to evaluate ToolTimeout expression in TestMCPServerToolCallTimeout\n")
			os.Exit(1)
		}
		found = true
		got = d
		return false
	})

	if !found {
		fmt.Fprintf(os.Stderr, "newConcurrentTestMCP call not found in TestMCPServerToolCallTimeout\n")
		os.Exit(1)
	}
	const minRequired = 120 * time.Millisecond
	const readResponseLimit = 5 * time.Second
	if got <= minRequired || got >= readResponseLimit {
		fmt.Fprintf(os.Stderr, "TestMCPServerToolCallTimeout ToolTimeout = %s, want > %s and < %s\n", got, minRequired, readResponseLimit)
		os.Exit(1)
	}
	fmt.Printf("TestMCPServerToolCallTimeout ToolTimeout = %s\n", got)
}
