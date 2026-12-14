package analyzer

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"

	"github.com/Pluto-lxf/diffshield/internal/diffparse"
)

// goSinkMethods are method/function names that almost always return an error on mutating or I/O paths.
var goSinkMethods = map[string]bool{
	"Write": true, "WriteString": true, "WriteFile": true, "WriteTo": true,
	"Exec": true, "ExecContext": true, "Query": true, "QueryContext": true,
	"Commit": true, "Rollback": true, "Save": true, "Update": true, "Insert": true, "Delete": true, "Create": true,
	"Remove": true, "RemoveAll": true, "Mkdir": true, "MkdirAll": true, "Rename": true, "Chmod": true,
	"Marshal": true, "Unmarshal": true, "Encode": true, "Decode": true,
	"Flush": true, "Sync": true, "Set": true, "Publish": true, "Send": true,
}

// analyzeGoFileAST uses Go's real parser and AST when the target Go file exists on disk.
// Returns (findings, handled). When handled is false (e.g. --stdin mode or syntax error),
// callers fall back to the diff-line scanner.
func analyzeGoFileAST(ctx AnalysisContext, fd diffparse.FileDiff) ([]Finding, bool) {
	if !ctx.UseDisk || ctx.RepoRoot == "" || fd.IsDeleted {
		return nil, false
	}
	fullPath := filepath.Join(ctx.RepoRoot, filepath.FromSlash(fd.Path()))
	src, err := os.ReadFile(fullPath)
	if err != nil {
		return nil, false
	}

	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, fullPath, src, parser.ParseComments)
	if err != nil {
		// Unparseable Go file (e.g. partial patch): fall back to line-based scanning.
		return nil, false
	}

	addedLines := fd.AddedLineNumbers()
	if len(addedLines) == 0 {
		return nil, true
	}
	srcLines := strings.Split(strings.ReplaceAll(string(src), "\r\n", "\n"), "\n")
	lineText := func(n int) string {
		if n >= 1 && n <= len(srcLines) {
			return strings.TrimSpace(srcLines[n-1])
		}
		return ""
	}

	var findings []Finding
	isTest := IsTestFile(fd.Path())

	// 1. DS101: Real //nolint comment directives on added lines (ignores strings automatically).
	for _, cg := range file.Comments {
		for _, c := range cg.List {
			line := fset.Position(c.Pos()).Line
			if !addedLines[line] {
				continue
			}
			trimmed := strings.TrimSpace(c.Text)
			if isGoNoLintComment(trimmed) {
				findings = append(findings, Finding{
					RuleID:   "DS101",
					Category: CategorySuppression,
					Severity: SeverityError,
					File:     fd.Path(),
					Line:     line,
					Title:    "Go linter suppression added (//nolint)",
					Message:  fmt.Sprintf("Added Go linter suppression directive: %s", trimmed),
					FixHint:  "Fix the linter violation instead of silencing it with //nolint.",
					Snippet:  lineText(line),
				})
			}
		}
	}

	// 2. AST walk for DS201 (t.Skip*), DS204 (tautological asserts), DS301 (error swallows), DS502 (runtime.Breakpoint).
	ast.Inspect(file, func(n ast.Node) bool {
		if n == nil {
			return false
		}
		line := fset.Position(n.Pos()).Line

		switch node := n.(type) {
		case *ast.CallExpr:
			if !addedLines[line] {
				return true
			}
			if sel, ok := node.Fun.(*ast.SelectorExpr); ok {
				name := sel.Sel.Name
				// DS502: runtime.Breakpoint()
				if ident, ok := sel.X.(*ast.Ident); ok && ident.Name == "runtime" && name == "Breakpoint" {
					findings = append(findings, Finding{
						RuleID:   "DS502",
						Category: CategoryGuardrails,
						Severity: SeverityWarning,
						File:     fd.Path(),
						Line:     line,
						Title:    "Debugger breakpoint leftover added",
						Message:  "Added runtime.Breakpoint() debugging call.",
						FixHint:  "Remove temporary debugging breakpoints before committing.",
						Snippet:  lineText(line),
					})
				}
				// DS201: t.Skip / t.Skipf / t.SkipNow in test files
				if isTest && (name == "Skip" || name == "Skipf" || name == "SkipNow") {
					findings = append(findings, Finding{
						RuleID:   "DS201",
						Category: CategoryTests,
						Severity: SeverityError,
						File:     fd.Path(),
						Line:     line,
						Title:    "Test skipped or disabled",
						Message:  fmt.Sprintf("Added %s() call that skips test execution.", name),
						FixHint:  "Fix the underlying test or production bug instead of skipping the test.",
						Snippet:  lineText(line),
					})
				}
				// DS204: Tautological assertions in test files
				if isTest && isGoTautologicalAssert(sel, node.Args) {
					findings = append(findings, Finding{
						RuleID:   "DS204",
						Category: CategoryTests,
						Severity: SeverityError,
						File:     fd.Path(),
						Line:     line,
						Title:    "Tautological test assertion added",
						Message:  "Added a vacuous assertion comparing identical constants or literal true.",
						FixHint:  "Assert against actual behavior or computed results instead of constants.",
						Snippet:  lineText(line),
					})
				}
			}

		case *ast.AssignStmt:
			if !addedLines[line] || len(node.Rhs) != 1 {
				return true
			}
			call, ok := node.Rhs[0].(*ast.CallExpr)
			if !ok {
				return true
			}
			if reason := checkGoBlankDiscard(node.Lhs, call); reason != "" {
				findings = append(findings, Finding{
					RuleID:   "DS301",
					Category: CategoryErrors,
					Severity: SeverityError,
					File:     fd.Path(),
					Line:     line,
					Title:    "Go error silently discarded",
					Message:  reason,
					FixHint:  "Capture and handle or propagate the returned error.",
					Snippet:  lineText(line),
				})
			}

		case *ast.IfStmt:
			// Check if the `if` line OR any line inside the `if` header/body was added.
			endLine := fset.Position(node.End()).Line
			if !hasAnyAddedLine(addedLines, line, endLine) {
				return true
			}
			if isErrNotNilCond(node.Cond) && isEmptyOrNoopErrBody(node.Body) {
				findings = append(findings, Finding{
					RuleID:   "DS301",
					Category: CategoryErrors,
					Severity: SeverityError,
					File:     fd.Path(),
					Line:     line,
					Title:    "Go error silently discarded",
					Message:  "Empty `if err != nil {}` block silently swallows errors.",
					FixHint:  "Return, wrap, or explicitly handle the error instead of leaving the branch empty.",
					Snippet:  lineText(line),
				})
			}
		}
		return true
	})

	return findings, true
}

func hasAnyAddedLine(added map[int]bool, start, end int) bool {
	for l := start; l <= end; l++ {
		if added[l] {
			return true
		}
	}
	return false
}

func isGoNoLintComment(comment string) bool {
	if !strings.HasPrefix(comment, "//") && !strings.HasPrefix(comment, "/*") {
		return false
	}
	body := strings.TrimPrefix(comment, "//")
	body = strings.TrimPrefix(body, "/*")
	body = strings.TrimSpace(body)
	return strings.HasPrefix(body, "nolint") &&
		(len(body) == len("nolint") || body[len("nolint")] == ':' || body[len("nolint")] == ' ' || body[len("nolint")] == '\t')
}

func checkGoBlankDiscard(lhs []ast.Expr, call *ast.CallExpr) string {
	// Skip fmt.Print* / strings.Builder / bytes.Buffer / hash writes where return value is commonly ignored.
	callName, receiver := extractGoCallTarget(call)
	if isBenignGoDiscard(receiver, callName) {
		return ""
	}

	// Case 1: Multi-value assignment where ALL or trailing return values are blanked (e.g. `_, _ = fn()` or `res, _ = db.Query()`).
	if len(lhs) >= 2 {
		lastIsBlank := isBlankIdent(lhs[len(lhs)-1])
		allBlank := true
		for _, expr := range lhs {
			if !isBlankIdent(expr) {
				allBlank = false
				break
			}
		}
		if allBlank {
			return fmt.Sprintf("Blank-identifier assignment discards all return values (including error) from %s().", formatGoTarget(receiver, callName))
		}
		// Single trailing `_` on a known error-returning sink method (e.g. `n, _ := f.Write(b)` or `res, _ := db.Exec(...)`).
		if lastIsBlank && goSinkMethods[callName] {
			return fmt.Sprintf("Trailing blank identifier discards error from %s().", formatGoTarget(receiver, callName))
		}
		return ""
	}

	// Case 2: Single `_ = fn(...)` on known mutating/IO/error-returning sinks.
	if len(lhs) == 1 && isBlankIdent(lhs[0]) && goSinkMethods[callName] {
		return fmt.Sprintf("Blank-identifier assignment discards error from %s().", formatGoTarget(receiver, callName))
	}
	return ""
}

func extractGoCallTarget(call *ast.CallExpr) (funcName string, receiver string) {
	switch fn := call.Fun.(type) {
	case *ast.SelectorExpr:
		funcName = fn.Sel.Name
		if id, ok := fn.X.(*ast.Ident); ok {
			receiver = id.Name
		}
	case *ast.Ident:
		funcName = fn.Name
	}
	return funcName, receiver
}

func formatGoTarget(receiver, name string) string {
	if receiver != "" && name != "" {
		return receiver + "." + name
	}
	if name != "" {
		return name
	}
	return "call"
}

func isBenignGoDiscard(receiver, name string) bool {
	if receiver == "fmt" && strings.HasPrefix(name, "Print") {
		return true
	}
	if (receiver == "sb" || receiver == "buf" || receiver == "b" || receiver == "builder") &&
		(name == "Write" || name == "WriteString" || name == "WriteByte" || name == "WriteRune") {
		return true
	}
	// Type assertions (`v, _ := x.(T)`), map lookups (`v, _ := m[k]`) are not CallExprs so already excluded.
	return false
}

func isBlankIdent(e ast.Expr) bool {
	id, ok := e.(*ast.Ident)
	return ok && id.Name == "_"
}

func isErrNotNilCond(cond ast.Expr) bool {
	bin, ok := cond.(*ast.BinaryExpr)
	if !ok || bin.Op != token.NEQ {
		return false
	}
	return (isIdentMatchingErr(bin.X) && isNilIdent(bin.Y)) ||
		(isNilIdent(bin.X) && isIdentMatchingErr(bin.Y))
}

func isIdentMatchingErr(e ast.Expr) bool {
	id, ok := e.(*ast.Ident)
	if !ok {
		return false
	}
	lower := strings.ToLower(id.Name)
	return lower == "err" || strings.HasSuffix(lower, "err") || strings.HasPrefix(lower, "err")
}

func isNilIdent(e ast.Expr) bool {
	id, ok := e.(*ast.Ident)
	return ok && id.Name == "nil"
}

func isEmptyOrNoopErrBody(body *ast.BlockStmt) bool {
	if body == nil {
		return false
	}
	return len(body.List) == 0
}

func isGoTautologicalAssert(sel *ast.SelectorExpr, args []ast.Expr) bool {
	pkg, ok := sel.X.(*ast.Ident)
	if !ok || (pkg.Name != "assert" && pkg.Name != "require") {
		return false
	}
	name := sel.Sel.Name
	// assert.True(t, true) / assert.False(t, false)
	if name == "True" && len(args) >= 2 {
		if id, ok := args[1].(*ast.Ident); ok && id.Name == "true" {
			return true
		}
	}
	if name == "False" && len(args) >= 2 {
		if id, ok := args[1].(*ast.Ident); ok && id.Name == "false" {
			return true
		}
	}
	// assert.Equal(t, 1, 1) / assert.Equal(t, "a", "a") / assert.Equal(t, true, true)
	if (name == "Equal" || name == "Equalf" || name == "Exactly") && len(args) >= 3 {
		if lit1, ok1 := args[1].(*ast.BasicLit); ok1 {
			if lit2, ok2 := args[2].(*ast.BasicLit); ok2 && lit1.Kind == lit2.Kind && lit1.Value == lit2.Value {
				return true
			}
		}
		if id1, ok1 := args[1].(*ast.Ident); ok1 {
			if id2, ok2 := args[2].(*ast.Ident); ok2 &&
				(id1.Name == "true" || id1.Name == "false" || id1.Name == "nil") &&
				id1.Name == id2.Name {
				return true
			}
		}
	}
	return false
}
