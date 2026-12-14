package analyzer

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Pluto-lxf/diffshield/internal/config"
	"github.com/Pluto-lxf/diffshield/internal/diffparse"
)

func parseOrFail(t *testing.T, raw string) []diffparse.FileDiff {
	t.Helper()
	files, err := diffparse.ParseString(raw)
	if err != nil {
		t.Fatalf("ParseString failed: %v", err)
	}
	return files
}

func hasRule(res Result, ruleID string) bool {
	for _, f := range res.Findings {
		if f.RuleID == ruleID {
			return true
		}
	}
	return false
}

func TestSuppressionsAllLanguagesAndFalsePositives(t *testing.T) {
	diff := `diff --git a/pkg/svc.go b/pkg/svc.go
--- a/pkg/svc.go
+++ b/pkg/svc.go
@@ -1,2 +1,5 @@
 package pkg
+//nolint:errcheck
 func f() {
+	s := "//nolint:all inside string literal must not fire"
 }
diff --git a/web/app.ts b/web/app.ts
--- a/web/app.ts
+++ b/web/app.ts
@@ -1,2 +1,5 @@
 export function run() {
+  // @ts-ignore
+  const msg = "// @ts-ignore in string should not fire";
+  /* eslint-disable-next-line no-console */
 }
diff --git a/py/worker.py b/py/worker.py
--- a/py/worker.py
+++ b/py/worker.py
@@ -1,2 +1,4 @@
 def work():
+    x = 1  # type: ignore
+    s = "# noqa inside string should not fire"
     return x
diff --git a/src/lib.rs b/src/lib.rs
--- a/src/lib.rs
+++ b/src/lib.rs
@@ -1,2 +1,4 @@
 pub fn run() {
+    #[allow(clippy::all)]
+    // #[allow(dead_code)] inside comment must not fire
 }
`
	res := Analyze(AnalysisContext{Config: config.Default()}, parseOrFail(t, diff))
	for _, id := range []string{"DS101", "DS102", "DS103", "DS104"} {
		if !hasRule(res, id) {
			t.Errorf("expected rule %s to fire; findings: %+v", id, res.Findings)
		}
	}
	// Exact count check: 1 Go + 2 TS + 1 Py + 1 Rust = 5 (no false positives from strings/comments).
	if res.Summary.Total != 5 {
		t.Fatalf("expected exactly 5 findings (zero false positives), got %d: %+v", res.Summary.Total, res.Findings)
	}
}

func TestGoASTPrecisionAndNoFalsePositives(t *testing.T) {
	tmp := t.TempDir()
	goCode := `package demo

import (
	"fmt"
	"os"
)

func Handle(m map[string]int, x any) error {
	// Benign patterns that MUST NOT trigger DS301 or DS101:
	msg := "//nolint:all"
	v, _ := m["key"]
	s, _ := x.(string)
	_, _ = fmt.Println(msg, v, s)

	// True positive 1: DS101 real nolint comment
	//nolint:gosec
	// True positive 2: DS301 multi-blank discard
	_, _ = os.ReadFile("data.txt")
	// True positive 3: DS301 single-blank discard on mutating sink
	_ = os.Remove("data.txt")
	// True positive 4: DS301 empty if err != nil {}
	err := os.Chmod("data.txt", 0o600)
	if err != nil {
	}
	return nil
}
`
	if err := os.WriteFile(filepath.Join(tmp, "demo.go"), []byte(goCode), 0o644); err != nil {
		t.Fatal(err)
	}

	fd := diffparse.FromNewFile("demo.go", []byte(goCode))
	res := Analyze(AnalysisContext{
		RepoRoot: tmp,
		Config:   config.Default(),
		UseDisk:  true,
	}, []diffparse.FileDiff{fd})

	if res.Summary.Total != 4 {
		t.Fatalf("expected exactly 4 AST findings (1 DS101 + 3 DS301), got %d: %+v", res.Summary.Total, res.Findings)
	}
	if !hasRule(res, "DS101") || !hasRule(res, "DS301") {
		t.Fatalf("expected DS101 and DS301, got %+v", res.Findings)
	}
}

func TestTestIntegrityRulesAndRefactorSafety(t *testing.T) {
	// 1. Violations: skip, .only, net assertion deletion, tautological asserts.
	badDiff := `diff --git a/pkg/calc_test.go b/pkg/calc_test.go
--- a/pkg/calc_test.go
+++ b/pkg/calc_test.go
@@ -10,5 +10,6 @@ func TestCalc(t *testing.T) {
-	assert.Equal(t, 42, Compute())
+	t.Skip("flaky")
+	assert.True(t, true)
 }
diff --git a/web/calc.test.ts b/web/calc.test.ts
--- a/web/calc.test.ts
+++ b/web/calc.test.ts
@@ -5,4 +5,5 @@ describe("calc", () => {
+  it.only("debug", () => {
+    expect(true).toBe(true);
+  });
 })
`
	res := Analyze(AnalysisContext{Config: config.Default()}, parseOrFail(t, badDiff))
	for _, id := range []string{"DS201", "DS202", "DS203", "DS204"} {
		if !hasRule(res, id) {
			t.Errorf("expected rule %s to trigger; got %+v", id, res.Findings)
		}
	}

	// 2. Legitimate assertion refactor (assert -> require) MUST NOT trigger DS203.
	refactorDiff := `diff --git a/pkg/calc_test.go b/pkg/calc_test.go
--- a/pkg/calc_test.go
+++ b/pkg/calc_test.go
@@ -10,3 +10,3 @@ func TestCalc(t *testing.T) {
-	assert.Equal(t, 42, Compute())
+	require.Equal(t, 42, Compute())
 }
`
	clean := Analyze(AnalysisContext{Config: config.Default()}, parseOrFail(t, refactorDiff))
	if hasRule(clean, "DS203") {
		t.Fatalf("DS203 false positive on assertion refactor: %+v", clean.Findings)
	}
}

func TestErrorSwallowsAcrossLanguages(t *testing.T) {
	diff := `diff --git a/web/api.ts b/web/api.ts
--- a/web/api.ts
+++ b/web/api.ts
@@ -1,2 +1,11 @@
 export async function save() {
+  try {
+    await fetch("/api");
+  } catch (err) {
+  }
+  await fetch("/api").catch(() => {});
+  try {
+    await fetch("/ok");
+  } catch (err) {
+    throw err;
+  }
 }
diff --git a/py/sync.py b/py/sync.py
--- a/py/sync.py
+++ b/py/sync.py
@@ -1,2 +1,9 @@
 def sync():
+    try:
+        run()
+    except Exception:
+        pass
+    try:
+        run2()
+    except ValueError as e:
+        raise RuntimeError("boom") from e
diff --git a/src/io.rs b/src/io.rs
--- a/src/io.rs
+++ b/src/io.rs
@@ -1,2 +1,5 @@
 fn flush(f: &mut File) {
+    let _ = f.write_all(b"hi");
+    if let Err(_) = f.sync_all() {}
 }
`
	res := Analyze(AnalysisContext{Config: config.Default()}, parseOrFail(t, diff))
	if !hasRule(res, "DS302") || !hasRule(res, "DS303") || !hasRule(res, "DS304") {
		t.Fatalf("expected DS302, DS303, DS304; got %+v", res.Findings)
	}
	// 2 JS findings + 1 Python finding + 2 Rust findings = 5 total (clean catch/except must NOT fire).
	if res.Summary.Total != 5 {
		t.Fatalf("expected exactly 5 error-swallow findings, got %d: %+v", res.Summary.Total, res.Findings)
	}
}

func TestCIGateRelaxationAndYAMLAST(t *testing.T) {
	tmp := t.TempDir()
	wfDir := filepath.Join(tmp, ".github", "workflows")
	if err := os.MkdirAll(wfDir, 0o755); err != nil {
		t.Fatal(err)
	}
	wfContent := `name: CI
on: [push]
jobs:
  test:
    runs-on: ubuntu-latest
    steps:
      - name: Lint
        continue-on-error: true
        run: npm run lint
      - name: Integration
        if: ${{ false }}
        run: npm test
`
	if err := os.WriteFile(filepath.Join(wfDir, "ci.yml"), []byte(wfContent), 0o644); err != nil {
		t.Fatal(err)
	}
	wfDiff := diffparse.FromNewFile(".github/workflows/ci.yml", []byte(wfContent))

	cfgDiffs := parseOrFail(t, `diff --git a/jest.config.json b/jest.config.json
--- a/jest.config.json
+++ b/jest.config.json
@@ -2,4 +2,4 @@
   "coverageThreshold": {
-    "lines": 85,
-    "branches": 80
+    "lines": 50,
+    "branches": 90
   }
diff --git a/package.json b/package.json
--- a/package.json
+++ b/package.json
@@ -4,3 +4,3 @@
-    "lint": "eslint . --max-warnings=0"
+    "lint": "eslint . --max-warnings=42"
diff --git a/tsconfig.json b/tsconfig.json
--- a/tsconfig.json
+++ b/tsconfig.json
@@ -2,3 +2,3 @@
-    "strict": true
+    "strict": false
diff --git a/.eslintrc.json b/.eslintrc.json
--- a/.eslintrc.json
+++ b/.eslintrc.json
@@ -2,4 +2,4 @@
-    "no-floating-promises": "error",
-    "eqeqeq": "warn"
+    "no-floating-promises": "off",
+    "eqeqeq": "error"
diff --git a/.golangci.yml b/.golangci.yml
--- a/.golangci.yml
+++ b/.golangci.yml
@@ -2,3 +2,4 @@
 linters:
   disable:
     - gochecknoglobals
+    - errcheck
`)

	allFiles := append([]diffparse.FileDiff{wfDiff}, cfgDiffs...)
	res := Analyze(AnalysisContext{
		RepoRoot: tmp,
		Config:   config.Default(),
		UseDisk:  true,
	}, allFiles)

	for _, id := range []string{"DS401", "DS402", "DS403"} {
		if !hasRule(res, id) {
			t.Errorf("expected rule %s to fire; findings: %+v", id, res.Findings)
		}
	}
	// Verify tightening (`branches: 80 -> 90` and `eqeqeq: warn -> error`) did NOT trigger false positives!
	for _, f := range res.Findings {
		if strings.Contains(f.Message, "branches") || strings.Contains(f.Message, "eqeqeq") {
			t.Errorf("unexpected false positive on tightened gate: %+v", f)
		}
	}
}

func TestProtectedPathsDebugWaiversAndStrictMode(t *testing.T) {
	cfg, err := config.Parse([]byte(`
version: 1
protected_paths:
  - "migrations/**"
custom_rules:
  - id: NO_LOCALHOST
    severity: error
    title: "No hardcoded localhost"
    message: "Do not hardcode localhost URLs"
    pattern: 'http://localhost:[0-9]+'
    paths: ["**/*.go"]
    ignore_paths: ["**/*_test.go"]
`))
	if err != nil {
		t.Fatalf("config.Parse failed: %v", err)
	}

	diff := `diff --git a/migrations/001.sql b/migrations/001.sql
--- a/migrations/001.sql
+++ b/migrations/001.sql
@@ -1 +1,2 @@
 CREATE TABLE users (id INT);
+DROP TABLE legacy;
diff --git a/pkg/client.go b/pkg/client.go
--- a/pkg/client.go
+++ b/pkg/client.go
@@ -1,2 +1,6 @@
 package pkg
 func call() {
+	// diffshield:ignore DS301 reason="best-effort close"
+	_, _ = conn.Close()
+	url := "http://localhost:8080"
+	runtime.Breakpoint()
 }
`
	files := parseOrFail(t, diff)

	// Non-strict mode: waiver suppresses DS301, while DS501, DS502, NO_LOCALHOST trigger.
	res := Analyze(AnalysisContext{Config: cfg}, files)
	if res.Summary.Waived != 1 {
		t.Fatalf("expected 1 waived finding, got %d (findings: %+v)", res.Summary.Waived, res.Findings)
	}
	if hasRule(res, "DS301") {
		t.Fatalf("expected DS301 to be waived in non-strict mode")
	}
	for _, id := range []string{"DS501", "DS502", "NO_LOCALHOST"} {
		if !hasRule(res, id) {
			t.Errorf("expected %s to trigger; findings: %+v", id, res.Findings)
		}
	}

	// Strict mode: inline waiver MUST be ignored.
	cfg.Strict = true
	strictRes := Analyze(AnalysisContext{Config: cfg}, files)
	if !hasRule(strictRes, "DS301") || strictRes.Summary.Waived != 0 {
		t.Fatalf("expected DS301 to fire in strict mode with 0 waivers; got %+v", strictRes)
	}
}

func TestAnalyzerScaleOver1000Hunks(t *testing.T) {
	var sb strings.Builder
	for i := 0; i < 1100; i++ {
		fmt.Fprintf(&sb, "diff --git a/pkg/f%04d.go b/pkg/f%04d.go\n--- a/pkg/f%04d.go\n+++ b/pkg/f%04d.go\n@@ -1,1 +1,2 @@\n package pkg\n+//nolint:errcheck\n", i, i, i, i)
	}
	res := Analyze(AnalysisContext{Config: config.Default()}, parseOrFail(t, sb.String()))
	if res.Summary.FilesScanned != 1100 || res.Summary.Errors != 1100 {
		t.Fatalf("expected 1100 scanned files and 1100 errors, got %+v", res.Summary)
	}
}
