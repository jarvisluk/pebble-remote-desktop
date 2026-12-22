package archcheck

import (
	"fmt"
	"go/ast"
	"go/build/constraint"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

const procutilImportPath = "github.com/jarvisluk/pebble-kit/procutil"

var nonWindowsGOOS = map[string]bool{
	"aix":       true,
	"android":   true,
	"darwin":    true,
	"dragonfly": true,
	"freebsd":   true,
	"illumos":   true,
	"ios":       true,
	"js":        true,
	"linux":     true,
	"netbsd":    true,
	"openbsd":   true,
	"plan9":     true,
	"solaris":   true,
	"wasip1":    true,
}

func isWindowsReachableFile(filename string, src []byte) bool {
	base := strings.TrimSuffix(filepath.Base(filename), ".go")
	parts := strings.Split(base, "_")
	if len(parts) >= 2 {
		last := parts[len(parts)-1]
		if nonWindowsGOOS[last] {
			return false
		}
		if len(parts) >= 3 && nonWindowsGOOS[parts[len(parts)-2]] {
			return false
		}
	}

	for _, line := range strings.Split(string(src), "\n") {
		trim := strings.TrimSpace(line)
		if trim == "" {
			continue
		}
		if !strings.HasPrefix(trim, "//") {
			break
		}
		if strings.HasPrefix(trim, "//go:build") {
			expr, err := constraint.Parse(trim)
			if err != nil {
				return true
			}
			// Consider the file Windows-reachable if it compiles on Windows under
			// either default or wails build tags.
			eval := func(wails bool) bool {
				return expr.Eval(func(tag string) bool {
					switch tag {
					case "windows", "amd64", "arm64", "gc", "cgo":
						return true
					case "wails":
						return wails
					default:
						return false
					}
				})
			}
			return eval(false) || eval(true)
		}
	}
	return true
}

func checkHideWindowInSource(relPath string, src []byte) ([]string, error) {
	if !isWindowsReachableFile(relPath, src) {
		return nil, nil
	}

	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, relPath, src, parser.ParseComments)
	if err != nil {
		return nil, err
	}

	var execAlias, procutilAlias string
	for _, imp := range file.Imports {
		importPath, err := strconv.Unquote(imp.Path.Value)
		if err != nil {
			continue
		}
		if importPath == "os/exec" {
			if imp.Name != nil {
				if imp.Name.Name == "_" {
					continue
				}
				execAlias = imp.Name.Name
			} else {
				execAlias = "exec"
			}
		}
		if importPath == procutilImportPath {
			if imp.Name != nil {
				if imp.Name.Name == "_" {
					continue
				}
				procutilAlias = imp.Name.Name
			} else {
				procutilAlias = "procutil"
			}
		}
	}
	if execAlias == "" {
		return nil, nil
	}

	lines := strings.Split(string(src), "\n")
	hasAllowComment := func(lineNo int) bool {
		if lineNo >= 1 && lineNo <= len(lines) {
			if strings.Contains(lines[lineNo-1], "hidewindow:allow") {
				return true
			}
		}
		if lineNo >= 2 && lineNo-2 < len(lines) {
			if strings.Contains(lines[lineNo-2], "hidewindow:allow") {
				return true
			}
		}
		return false
	}

	isExecCommandCall := func(expr ast.Expr) bool {
		call, ok := expr.(*ast.CallExpr)
		if !ok {
			return false
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok {
			return false
		}
		id, ok := sel.X.(*ast.Ident)
		if !ok {
			return false
		}
		if id.Name != execAlias {
			return false
		}
		return sel.Sel.Name == "Command" || sel.Sel.Name == "CommandContext"
	}

	isHideWindowCallFor := func(stmt ast.Stmt, varName string) bool {
		if procutilAlias == "" || varName == "" {
			return false
		}
		exprStmt, ok := stmt.(*ast.ExprStmt)
		if !ok {
			return false
		}
		call, ok := exprStmt.X.(*ast.CallExpr)
		if !ok || len(call.Args) != 1 {
			return false
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok {
			return false
		}
		pkgID, ok := sel.X.(*ast.Ident)
		if !ok || pkgID.Name != procutilAlias {
			return false
		}
		if sel.Sel.Name != "HideWindow" && sel.Sel.Name != "HideWindowNoConsole" {
			return false
		}
		argID, ok := call.Args[0].(*ast.Ident)
		return ok && argID.Name == varName
	}

	startsOrRunsVar := func(stmt ast.Stmt, varName string) bool {
		found := false
		ast.Inspect(stmt, func(n ast.Node) bool {
			if found {
				return false
			}
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			id, ok := sel.X.(*ast.Ident)
			if !ok || id.Name != varName {
				return true
			}
			switch sel.Sel.Name {
			case "Run", "Start", "Output", "CombinedOutput":
				found = true
				return false
			}
			return true
		})
		return found
	}

	isRuntimeGOOSExpr := func(expr ast.Expr) bool {
		sel, ok := expr.(*ast.SelectorExpr)
		if !ok {
			return false
		}
		id, ok := sel.X.(*ast.Ident)
		return ok && id.Name == "runtime" && sel.Sel.Name == "GOOS"
	}

	stringLitVal := func(expr ast.Expr) (string, bool) {
		lit, ok := expr.(*ast.BasicLit)
		if !ok || lit.Kind != token.STRING {
			return "", false
		}
		val, err := strconv.Unquote(lit.Value)
		return val, err == nil
	}

	caseExcludesWindows := func(cc *ast.CaseClause) bool {
		if len(cc.List) == 0 {
			// default case can run on Windows unless all windows cases are handled separately
			return false
		}
		for _, expr := range cc.List {
			val, ok := stringLitVal(expr)
			if !ok || val == "windows" {
				return false
			}
		}
		return true
	}

	ifCondExcludesWindows := func(cond ast.Expr) bool {
		bin, ok := cond.(*ast.BinaryExpr)
		if !ok {
			return false
		}
		var other ast.Expr
		if isRuntimeGOOSExpr(bin.X) {
			other = bin.Y
		} else if isRuntimeGOOSExpr(bin.Y) {
			other = bin.X
		} else {
			return false
		}
		val, ok := stringLitVal(other)
		if !ok {
			return false
		}
		switch bin.Op {
		case token.NEQ:
			return val == "windows"
		case token.EQL:
			return val != "windows"
		default:
			return false
		}
	}

	var violations []string

	var checkStmts func(stmts []ast.Stmt, skipWindows bool)
	checkStmts = func(stmts []ast.Stmt, skipWindows bool) {
		for i, stmt := range stmts {
			switch s := stmt.(type) {
			case *ast.AssignStmt:
				if skipWindows {
					continue
				}
				for rhsIdx, rhs := range s.Rhs {
					if !isExecCommandCall(rhs) {
						ast.Inspect(rhs, func(n ast.Node) bool {
							if call, ok := n.(*ast.CallExpr); ok && isExecCommandCall(call) {
								lineNo := fset.Position(call.Pos()).Line
								if !hasAllowComment(lineNo) {
									violations = append(violations, fmt.Sprintf("%s:%d: unguarded exec.Command* call must be assigned and passed to procutil.HideWindow or procutil.HideWindowNoConsole", filepath.ToSlash(relPath), lineNo))
								}
								return false
							}
							return true
						})
						continue
					}
					lineNo := fset.Position(rhs.Pos()).Line
					if hasAllowComment(lineNo) {
						continue
					}
					varName := ""
					if rhsIdx < len(s.Lhs) {
						if id, ok := s.Lhs[rhsIdx].(*ast.Ident); ok && id.Name != "_" {
							varName = id.Name
						}
					}
					if varName == "" {
						violations = append(violations, fmt.Sprintf("%s:%d: exec.Command* must be assigned and passed to procutil.HideWindow or procutil.HideWindowNoConsole", filepath.ToSlash(relPath), lineNo))
						continue
					}
					guarded := false
					for _, later := range stmts[i+1:] {
						if isHideWindowCallFor(later, varName) {
							guarded = true
							break
						}
						if startsOrRunsVar(later, varName) {
							break
						}
					}
					if !guarded {
						violations = append(violations, fmt.Sprintf("%s:%d: exec.Command* assigned to %q must call procutil.HideWindow(%s) or procutil.HideWindowNoConsole(%s) before running on Windows", filepath.ToSlash(relPath), lineNo, varName, varName, varName))
					}
				}
			case *ast.SwitchStmt:
				isGOOSSwitch := s.Tag != nil && isRuntimeGOOSExpr(s.Tag)
				if s.Body != nil {
					for _, bodyStmt := range s.Body.List {
						cc, ok := bodyStmt.(*ast.CaseClause)
						if !ok {
							continue
						}
						caseSkip := skipWindows || (isGOOSSwitch && caseExcludesWindows(cc))
						checkStmts(cc.Body, caseSkip)
					}
				}
			case *ast.IfStmt:
				if s.Body != nil {
					checkStmts(s.Body.List, skipWindows || ifCondExcludesWindows(s.Cond))
				}
				if s.Else != nil {
					elseSkip := skipWindows
					if bin, ok := s.Cond.(*ast.BinaryExpr); ok && bin.Op == token.EQL {
						if (isRuntimeGOOSExpr(bin.X) || isRuntimeGOOSExpr(bin.Y)) && !ifCondExcludesWindows(s.Cond) {
							elseSkip = true
						}
					}
					switch e := s.Else.(type) {
					case *ast.BlockStmt:
						checkStmts(e.List, elseSkip)
					case *ast.IfStmt:
						checkStmts([]ast.Stmt{e}, elseSkip)
					}
				}
			case *ast.BlockStmt:
				checkStmts(s.List, skipWindows)
			case *ast.ForStmt:
				if s.Body != nil {
					checkStmts(s.Body.List, skipWindows)
				}
			case *ast.RangeStmt:
				if s.Body != nil {
					checkStmts(s.Body.List, skipWindows)
				}
			case *ast.SelectStmt:
				if s.Body != nil {
					for _, bodyStmt := range s.Body.List {
						if cc, ok := bodyStmt.(*ast.CommClause); ok {
							checkStmts(cc.Body, skipWindows)
						}
					}
				}
			default:
				if skipWindows {
					continue
				}
				ast.Inspect(stmt, func(n ast.Node) bool {
					if call, ok := n.(*ast.CallExpr); ok && isExecCommandCall(call) {
						lineNo := fset.Position(call.Pos()).Line
						if !hasAllowComment(lineNo) {
							violations = append(violations, fmt.Sprintf("%s:%d: unguarded exec.Command* call must be assigned and passed to procutil.HideWindow or procutil.HideWindowNoConsole", filepath.ToSlash(relPath), lineNo))
						}
						return false
					}
					return true
				})
			}
		}
	}

	for _, decl := range file.Decls {
		if fn, ok := decl.(*ast.FuncDecl); ok && fn.Body != nil {
			checkStmts(fn.Body.List, false)
		}
	}

	return violations, nil
}

func TestWindowsExecCommandsUseHideWindow(t *testing.T) {
	t.Parallel()
	root := repoRoot(t)
	var violations []string
	dirs := []string{"cmd", "internal", "ui"}
	for _, relDir := range dirs {
		absDir := filepath.Join(root, relDir)
		if _, err := os.Stat(absDir); os.IsNotExist(err) {
			continue
		}
		err := filepath.WalkDir(absDir, func(path string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if d.IsDir() {
				return nil
			}
			name := d.Name()
			if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
				return nil
			}
			src, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			rel, _ := filepath.Rel(root, path)
			found, err := checkHideWindowInSource(filepath.ToSlash(rel), src)
			if err != nil {
				return fmt.Errorf("parse %s: %w", rel, err)
			}
			violations = append(violations, found...)
			return nil
		})
		if err != nil {
			t.Fatalf("walk %s: %v", relDir, err)
		}
	}
	if len(violations) > 0 {
		t.Fatalf("Windows-reachable exec.Command* calls missing pebble-kit/procutil HideWindow helper:\n%s", strings.Join(violations, "\n"))
	}
}

func TestHideWindowGuardCases(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name     string
		file     string
		src      string
		wantErrs int
	}{
		{
			name: "unguarded run",
			file: "cmd/app/main.go",
			src: `package app
import "os/exec"
func f() {
	cmd := exec.Command("cmd", "/c", "echo", "hi")
	_ = cmd.Run()
}`,
			wantErrs: 1,
		},
		{
			name: "chained call",
			file: "cmd/app/main.go",
			src: `package app
import "os/exec"
func f() {
	_, _ = exec.Command("whoami").Output()
}`,
			wantErrs: 1,
		},
		{
			name: "guarded with HideWindowNoConsole",
			file: "cmd/app/main.go",
			src: `package app
import (
	"os/exec"
	"github.com/jarvisluk/pebble-kit/procutil"
)
func f() {
	cmd := exec.Command("cmd", "/c", "start", "http://example.com")
	procutil.HideWindowNoConsole(cmd)
	_ = cmd.Start()
}`,
			wantErrs: 0,
		},
		{
			name: "guarded with HideWindow",
			file: "cmd/app/main.go",
			src: `package app
import (
	"os/exec"
	"github.com/jarvisluk/pebble-kit/procutil"
)
func f() {
	var cmd *exec.Cmd
	cmd = exec.Command("tool.exe")
	procutil.HideWindow(cmd)
	_ = cmd.Run()
}`,
			wantErrs: 0,
		},
		{
			name: "run called before HideWindow",
			file: "cmd/app/main.go",
			src: `package app
import (
	"os/exec"
	"github.com/jarvisluk/pebble-kit/procutil"
)
func f() {
	cmd := exec.Command("tool.exe")
	_ = cmd.Run()
	procutil.HideWindow(cmd)
}`,
			wantErrs: 1,
		},
		{
			name: "switch runtime.GOOS guarded on windows only",
			file: "cmd/app/main.go",
			src: `package app
import (
	"os/exec"
	"runtime"
	"github.com/jarvisluk/pebble-kit/procutil"
)
func f() {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("/usr/bin/open", "https://example.com")
	case "linux":
		cmd = exec.Command("xdg-open", "https://example.com")
	case "windows":
		cmd = exec.Command("cmd", "/c", "start", "https://example.com")
		procutil.HideWindowNoConsole(cmd)
	}
	_ = cmd.Start()
}`,
			wantErrs: 0,
		},
		{
			name: "switch runtime.GOOS missing helper on windows",
			file: "cmd/app/main.go",
			src: `package app
import (
	"os/exec"
	"runtime"
)
func f() {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("/usr/bin/open", "https://example.com")
	case "windows":
		cmd = exec.Command("cmd", "/c", "start", "https://example.com")
	}
	_ = cmd.Start()
}`,
			wantErrs: 1,
		},
		{
			name: "non-windows build tag skipped",
			file: "internal/foo/bar.go",
			src: `//go:build darwin

package foo
import "os/exec"
func f() {
	_ = exec.Command("open", "x").Run()
}`,
			wantErrs: 0,
		},
		{
			name: "non-windows filename suffix skipped",
			file: "internal/foo/bar_linux.go",
			src: `package foo
import "os/exec"
func f() {
	_ = exec.Command("xdg-open", "x").Run()
}`,
			wantErrs: 0,
		},
		{
			name: "aliased imports guarded",
			file: "cmd/app/main.go",
			src: `package app
import (
	myexec "os/exec"
	pu "github.com/jarvisluk/pebble-kit/procutil"
)
func f() {
	c := myexec.CommandContext(nil, "tool.exe")
	pu.HideWindowNoConsole(c)
	_ = c.Run()
}`,
			wantErrs: 0,
		},
		{
			name: "allow comment opt-out",
			file: "cmd/app/main.go",
			src: `package app
import "os/exec"
func f() {
	cmd := exec.Command("tool.exe") // hidewindow:allow interactive console required
	_ = cmd.Run()
}`,
			wantErrs: 0,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := checkHideWindowInSource(tc.file, []byte(tc.src))
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if len(got) != tc.wantErrs {
				t.Fatalf("expected %d violation(s), got %d: %v", tc.wantErrs, len(got), got)
			}
		})
	}
}
