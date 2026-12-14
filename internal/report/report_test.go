package report

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/Pluto-lxf/diffshield/internal/analyzer"
)

func sampleResult() analyzer.Result {
	return analyzer.Result{
		Findings: []analyzer.Finding{
			{
				RuleID:   "DS301",
				Category: analyzer.CategoryErrors,
				Severity: analyzer.SeverityError,
				File:     "internal/svc.go",
				Line:     42,
				Title:    "Go error silently discarded",
				Message:  "Blank-identifier assignment discards error.",
				FixHint:  "Check the returned error.",
				Snippet:  "_, _ = db.Exec(q)",
			},
			{
				RuleID:   "DS502",
				Category: analyzer.CategoryGuardrails,
				Severity: analyzer.SeverityWarning,
				File:     "web/app.ts",
				Line:     12,
				Title:    "Debugger breakpoint leftover added",
				Message:  "Added debugger statement.",
				Snippet:  "debugger;",
			},
		},
		Summary: analyzer.Summary{
			FilesScanned: 2,
			Total:        2,
			Errors:       1,
			Warnings:     1,
		},
	}
}

func TestWriteTextJSONSARIFGitHub(t *testing.T) {
	res := sampleResult()

	// 1. Text
	var textBuf bytes.Buffer
	if err := WriteText(&textBuf, res, TextOptions{Color: false}); err != nil {
		t.Fatalf("WriteText failed: %v", err)
	}
	txt := textBuf.String()
	for _, want := range []string{"DS301", "internal/svc.go:42", "DS502", "FAIL", "1 error(s), 1 warning(s)"} {
		if !strings.Contains(txt, want) {
			t.Errorf("text report missing %q:\n%s", want, txt)
		}
	}

	// 2. JSON (populated + empty non-null findings)
	var jsonBuf bytes.Buffer
	if err := WriteJSON(&jsonBuf, res); err != nil {
		t.Fatalf("WriteJSON failed: %v", err)
	}
	var decoded analyzer.Result
	if err := json.Unmarshal(jsonBuf.Bytes(), &decoded); err != nil {
		t.Fatalf("invalid JSON output: %v", err)
	}
	if len(decoded.Findings) != 2 || decoded.Summary.Errors != 1 {
		t.Fatalf("unexpected JSON roundtrip: %+v", decoded)
	}

	var emptyJSON bytes.Buffer
	if err := WriteJSON(&emptyJSON, analyzer.Result{}); err != nil {
		t.Fatalf("WriteJSON empty failed: %v", err)
	}
	if !strings.Contains(emptyJSON.String(), `"findings": []`) {
		t.Fatalf("expected non-null empty findings array, got:\n%s", emptyJSON.String())
	}

	// 3. SARIF v2.1.0
	var sarifBuf bytes.Buffer
	if err := WriteSARIF(&sarifBuf, res, "0.1.0"); err != nil {
		t.Fatalf("WriteSARIF failed: %v", err)
	}
	var sarif map[string]any
	if err := json.Unmarshal(sarifBuf.Bytes(), &sarif); err != nil {
		t.Fatalf("invalid SARIF JSON: %v", err)
	}
	if sarif["version"] != "2.1.0" {
		t.Fatalf("unexpected SARIF version: %v", sarif["version"])
	}
	runs := sarif["runs"].([]any)
	run0 := runs[0].(map[string]any)
	results := run0["results"].([]any)
	if len(results) != 2 {
		t.Fatalf("expected 2 SARIF results, got %d", len(results))
	}

	// 4. GitHub Annotations
	var ghBuf bytes.Buffer
	if err := WriteGitHubAnnotations(&ghBuf, res); err != nil {
		t.Fatalf("WriteGitHubAnnotations failed: %v", err)
	}
	gh := ghBuf.String()
	if !strings.Contains(gh, "::error file=internal/svc.go,line=42,") ||
		!strings.Contains(gh, "::warning file=web/app.ts,line=12,") {
		t.Fatalf("unexpected GitHub annotations:\n%s", gh)
	}
}
