package analyzer

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/Pluto-lxf/diffshield/internal/config"
	"github.com/Pluto-lxf/diffshield/internal/diffparse"
)

// Inline waiver format: `diffshield:ignore DS301 reason="best-effort close"`
// Requires a non-empty quoted reason so waivers stay auditable; disabled entirely when cfg.Strict is true.
var reWaiver = regexp.MustCompile(`diffshield:ignore\s+([A-Za-z0-9_,-]+)\s+reason\s*=\s*"([^"]+)"`)

// Analyze runs all enabled rules across the provided file diffs and returns deterministic, deduplicated results.
func Analyze(ctx AnalysisContext, files []diffparse.FileDiff) Result {
	if ctx.Config == nil {
		ctx.Config = config.Default()
	}

	res := Result{
		Findings: []Finding{},
	}

	seen := make(map[string]bool)

	for _, fd := range files {
		filePath := fd.Path()
		if filePath == "" {
			res.Summary.FilesSkipped++
			continue
		}

		// Protected paths are checked BEFORE ignore_paths? No: honour ignore_paths for generated/vendored files,
		// unless explicitly listed in protected_paths.
		isProtected := config.MatchesAnyGlob(filePath, ctx.Config.ProtectedPaths)
		if !isProtected && config.MatchesAnyGlob(filePath, ctx.Config.IgnorePaths) {
			res.Summary.FilesSkipped++
			continue
		}

		res.Summary.FilesScanned++
		var raw []Finding

		// DS501 protected paths apply even on binary/deleted files.
		if isProtected {
			raw = append(raw, analyzeProtectedPaths(ctx, fd)...)
		}

		if !fd.IsBinary && !fd.IsDeleted {
			lang := DetectLanguage(filePath)
			goASTHandled := false
			if lang == LangGo {
				var astFindings []Finding
				astFindings, goASTHandled = analyzeGoFileAST(ctx, fd)
				raw = append(raw, astFindings...)
			}
			raw = append(raw, analyzeSuppressions(fd, goASTHandled)...)
			raw = append(raw, analyzeTestIntegrity(fd, goASTHandled)...)
			raw = append(raw, analyzeErrorSwallows(fd, goASTHandled)...)
			raw = append(raw, analyzeCIGates(ctx, fd)...)
			raw = append(raw, analyzeDebugLeftovers(fd, goASTHandled)...)
			raw = append(raw, analyzeCustomRules(ctx, fd)...)
		}

		if len(raw) == 0 {
			continue
		}

		waivers := extractWaivers(ctx, fd)

		for _, f := range raw {
			if ctx.Config.IsRuleDisabled(f.RuleID) {
				continue
			}

			// Check inline auditable waiver unless strict mode is enabled.
			if !ctx.Config.Strict && isWaived(waivers, f.Line, f.RuleID) {
				res.Summary.Waived++
				continue
			}

			// Apply severity overrides.
			if override, ok := ctx.Config.SeverityOverrides[strings.ToUpper(f.RuleID)]; ok {
				f.Severity = Severity(override)
			}

			// Deduplicate identical (file, line, ruleID) hits.
			key := fmt.Sprintf("%s:%d:%s", f.File, f.Line, f.RuleID)
			if seen[key] {
				continue
			}
			seen[key] = true

			res.Findings = append(res.Findings, f)
		}
	}

	sort.Slice(res.Findings, func(i, j int) bool {
		a, b := res.Findings[i], res.Findings[j]
		if a.File != b.File {
			return a.File < b.File
		}
		if a.Line != b.Line {
			return a.Line < b.Line
		}
		return a.RuleID < b.RuleID
	})

	for _, f := range res.Findings {
		res.Summary.Total++
		if f.Severity == SeverityError {
			res.Summary.Errors++
		} else {
			res.Summary.Warnings++
		}
	}

	return res
}

// extractWaivers maps 1-based line numbers to sets of waived rule IDs.
// A waiver comment on line N waives findings on line N and line N+1.
func extractWaivers(ctx AnalysisContext, fd diffparse.FileDiff) map[int]map[string]bool {
	waivers := make(map[int]map[string]bool)
	recordLine := func(lineNo int, text string) {
		matches := reWaiver.FindAllStringSubmatch(text, -1)
		for _, m := range matches {
			reason := strings.TrimSpace(m[2])
			if reason == "" {
				continue
			}
			rules := strings.Split(m[1], ",")
			for _, targetLine := range []int{lineNo, lineNo + 1} {
				if waivers[targetLine] == nil {
					waivers[targetLine] = make(map[string]bool)
				}
				for _, r := range rules {
					id := strings.ToUpper(strings.TrimSpace(r))
					if id != "" {
						waivers[targetLine][id] = true
					}
				}
			}
		}
	}

	// Prefer full disk file when available so preceding context lines outside the hunk work too.
	if ctx.UseDisk && ctx.RepoRoot != "" && !fd.IsDeleted {
		fullPath := filepath.Join(ctx.RepoRoot, filepath.FromSlash(fd.Path()))
		if raw, err := os.ReadFile(fullPath); err == nil {
			lines := strings.Split(strings.ReplaceAll(string(raw), "\r\n", "\n"), "\n")
			for i, line := range lines {
				if strings.Contains(line, "diffshield:ignore") {
					recordLine(i+1, line)
				}
			}
			return waivers
		}
	}

	for _, h := range fd.Hunks {
		for _, l := range h.Lines {
			if l.Kind != diffparse.LineDeleted && l.NewLine > 0 && strings.Contains(l.Content, "diffshield:ignore") {
				recordLine(l.NewLine, l.Content)
			}
		}
	}
	return waivers
}

func isWaived(waivers map[int]map[string]bool, line int, ruleID string) bool {
	m := waivers[line]
	if m == nil {
		return false
	}
	return m[strings.ToUpper(ruleID)] || m["ALL"]
}
