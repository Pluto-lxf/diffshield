package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Pluto-lxf/diffshield/internal/analyzer"
)

func initTempRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	runCmd(t, dir, "git", "init", "-b", "main")
	runCmd(t, dir, "git", "config", "user.name", "Test User")
	runCmd(t, dir, "git", "config", "user.email", "test@example.com")
	writeFile(t, filepath.Join(dir, "main.go"), "package main\n\nfunc main() {}\n")
	runCmd(t, dir, "git", "add", ".")
	runCmd(t, dir, "git", "commit", "-m", "initial commit")
	return dir
}

func runCmd(t *testing.T, dir, name string, args ...string) {
	t.Helper()
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("command %s %v failed: %v\n%s", name, args, err, string(out))
	}
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestCLIEndToEndWorkingStagedBaseAndHook(t *testing.T) {
	repo := initTempRepo(t)

	// 1. Clean repo passes with exit 0.
	var out, errOut bytes.Buffer
	code := Run([]string{"check", "--dir", repo}, strings.NewReader(""), &out, &errOut)
	if code != 0 {
		t.Fatalf("clean repo expected exit 0, got %d (stderr=%s)", code, errOut.String())
	}

	// 2. Untracked Go file with silent error swallow triggers DS301 in check (exit 1) and claude-code hook (exit 2).
	writeFile(t, filepath.Join(repo, "bad.go"), "package main\nimport \"os\"\nfunc bad() {\n\t_ = os.Remove(\"x\")\n}\n")

	out.Reset()
	errOut.Reset()
	code = Run([]string{"check", "--dir", repo, "--format", "json"}, strings.NewReader(""), &out, &errOut)
	if code != 1 {
		t.Fatalf("expected exit 1 on untracked violation, got %d (out=%s, err=%s)", code, out.String(), errOut.String())
	}
	var res analyzer.Result
	if err := json.Unmarshal(out.Bytes(), &res); err != nil {
		t.Fatalf("invalid json output: %v", err)
	}
	if res.Summary.Errors != 1 || res.Findings[0].RuleID != "DS301" {
		t.Fatalf("unexpected findings: %+v", res)
	}

	// Hook mode (claude-code) MUST exit 2 and write feedback to stderr.
	out.Reset()
	errOut.Reset()
	code = Run([]string{"hook", "--dir", repo, "--format", "claude-code"}, strings.NewReader(""), &out, &errOut)
	if code != 2 {
		t.Fatalf("expected claude-code hook exit 2, got %d", code)
	}
	if !strings.Contains(errOut.String(), "DS301") {
		t.Fatalf("expected DS301 in hook stderr, got:\n%s", errOut.String())
	}

	// --staged ignores unstaged/untracked changes.
	out.Reset()
	errOut.Reset()
	code = Run([]string{"check", "--dir", repo, "--staged"}, strings.NewReader(""), &out, &errOut)
	if code != 0 {
		t.Fatalf("expected --staged exit 0 before git add, got %d", code)
	}

	// Branch PR check with --base main.
	runCmd(t, repo, "git", "checkout", "-b", "feat/bad")
	runCmd(t, repo, "git", "add", "bad.go")
	runCmd(t, repo, "git", "commit", "-m", "add bad file")

	out.Reset()
	errOut.Reset()
	code = Run([]string{"check", "--dir", repo, "--base", "main", "--format", "github"}, strings.NewReader(""), &out, &errOut)
	if code != 1 {
		t.Fatalf("expected --base main exit 1, got %d (err=%s)", code, errOut.String())
	}
	if !strings.Contains(out.String(), "::error file=bad.go,line=4,") {
		t.Fatalf("expected github annotation, got:\n%s", out.String())
	}
}

func TestCLIFaultInjectionAndFailClosed(t *testing.T) {
	repo := initTempRepo(t)

	// Invalid --base ref must fail with exit 2 (never silently pass).
	var out, errOut bytes.Buffer
	code := Run([]string{"check", "--dir", repo, "--base", "nonexistent-branch"}, strings.NewReader(""), &out, &errOut)
	if code != 2 {
		t.Fatalf("expected exit 2 on invalid base ref, got %d", code)
	}

	// Malformed .diffshield.yml must fail closed with exit 2 in BOTH check and hook.
	writeFile(t, filepath.Join(repo, ".diffshield.yml"), "version: 1\nunknown_typo: 123\n")
	out.Reset()
	errOut.Reset()
	if got := Run([]string{"check", "--dir", repo}, strings.NewReader(""), &out, &errOut); got != 2 {
		t.Fatalf("expected exit 2 on invalid config in check, got %d", got)
	}
	out.Reset()
	errOut.Reset()
	if got := Run([]string{"hook", "--dir", repo, "--format", "claude-code"}, strings.NewReader(""), &out, &errOut); got != 2 {
		t.Fatalf("expected exit 2 (fail-closed) on invalid config in hook, got %d", got)
	}

	// Mutually exclusive flags must exit 2.
	out.Reset()
	errOut.Reset()
	if got := Run([]string{"check", "--staged", "--stdin"}, strings.NewReader(""), &out, &errOut); got != 2 {
		t.Fatalf("expected exit 2 on conflicting flags, got %d", got)
	}
}

func TestCLIStdinInitAndRules(t *testing.T) {
	dir := t.TempDir()

	// init creates .diffshield.yml and refuses overwrite without --force.
	var out, errOut bytes.Buffer
	if code := Run([]string{"init", "--dir", dir}, strings.NewReader(""), &out, &errOut); code != 0 {
		t.Fatalf("init failed with %d: %s", code, errOut.String())
	}
	if code := Run([]string{"init", "--dir", dir}, strings.NewReader(""), &out, &errOut); code != 2 {
		t.Fatalf("second init without --force expected exit 2, got %d", code)
	}
	if code := Run([]string{"init", "--dir", dir, "--force"}, strings.NewReader(""), &out, &errOut); code != 0 {
		t.Fatalf("init --force expected exit 0, got %d", code)
	}

	// rules --json lists all built-in rules.
	out.Reset()
	errOut.Reset()
	if code := Run([]string{"rules", "--json"}, strings.NewReader(""), &out, &errOut); code != 0 {
		t.Fatalf("rules --json failed with %d", code)
	}
	var rules []analyzer.RuleMeta
	if err := json.Unmarshal(out.Bytes(), &rules); err != nil {
		t.Fatalf("invalid rules JSON: %v", err)
	}
	if len(rules) != len(analyzer.BuiltinRules()) || len(rules) < 15 {
		t.Fatalf("unexpected rules count: %d", len(rules))
	}

	// stdin SARIF mode.
	diff := "diff --git a/app.ts b/app.ts\n--- a/app.ts\n+++ b/app.ts\n@@ -1 +1,2 @@\n const a = 1;\n+// @ts-ignore\n"
	out.Reset()
	errOut.Reset()
	code := Run([]string{"check", "--dir", dir, "--stdin", "--format", "sarif"}, strings.NewReader(diff), &out, &errOut)
	if code != 1 {
		t.Fatalf("expected exit 1 for stdin TS suppression, got %d (err=%s)", code, errOut.String())
	}
	if !strings.Contains(out.String(), `"ruleId": "DS102"`) {
		t.Fatalf("expected SARIF ruleId DS102, got:\n%s", out.String())
	}
}
