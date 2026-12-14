package analyzer

import (
	"github.com/Pluto-lxf/diffshield/internal/config"
	"github.com/Pluto-lxf/diffshield/internal/diffparse"
)

// Severity indicates how strongly a finding should gate a change.
type Severity string

const (
	SeverityError   Severity = "error"
	SeverityWarning Severity = "warning"
)

// Category groups related rules for reporting and documentation.
type Category string

const (
	CategorySuppression Category = "suppressions"
	CategoryTests       Category = "tests"
	CategoryErrors      Category = "errors"
	CategoryCI          Category = "ci"
	CategoryGuardrails  Category = "guardrails"
	CategoryCustom      Category = "custom"
)

// RuleMeta describes a built-in rule.
type RuleMeta struct {
	ID              string   `json:"id"`
	Category        Category `json:"category"`
	DefaultSeverity Severity `json:"default_severity"`
	Languages       []string `json:"languages"`
	Title           string   `json:"title"`
	Description     string   `json:"description"`
	FixHint         string   `json:"fix_hint"`
}

// Finding represents a single violation discovered in a diff.
type Finding struct {
	RuleID   string   `json:"rule_id"`
	Category Category `json:"category"`
	Severity Severity `json:"severity"`
	File     string   `json:"file"`
	Line     int      `json:"line"`
	Title    string   `json:"title"`
	Message  string   `json:"message"`
	FixHint  string   `json:"fix_hint,omitempty"`
	Snippet  string   `json:"snippet,omitempty"`
}

// Summary aggregates report counts.
type Summary struct {
	FilesScanned int `json:"files_scanned"`
	FilesSkipped int `json:"files_skipped"`
	Total        int `json:"total"`
	Errors       int `json:"errors"`
	Warnings     int `json:"warnings"`
	Waived       int `json:"waived"`
}

// Result is the complete analysis outcome.
type Result struct {
	Findings []Finding `json:"findings"`
	Summary  Summary   `json:"summary"`
}

// ShouldFail reports whether findings meet or exceed the configured fail_on threshold.
func (r Result) ShouldFail(failOn string) bool {
	if failOn == string(SeverityWarning) {
		return r.Summary.Errors > 0 || r.Summary.Warnings > 0
	}
	return r.Summary.Errors > 0
}

// AnalysisContext provides shared read-only state to rule analyzers.
type AnalysisContext struct {
	RepoRoot string
	Config   *config.Config
	UseDisk  bool // true when RepoRoot contains the checked-out files matching the diff
}

// FileAnalyzer inspects a single parsed FileDiff and returns any raw findings.
type FileAnalyzer func(ctx AnalysisContext, fd diffparse.FileDiff) []Finding
