package analyzer

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/Pluto-lxf/diffshield/internal/diffparse"
)

var (
	reJSSuppression = regexp.MustCompile(`(?i)(@ts-ignore|@ts-nocheck|@ts-expect-error|eslint-disable(?:-next-line|-line)?|biome-ignore|oxlint-disable(?:-next-line|-line)?)`)
	rePySuppression = regexp.MustCompile(`(?i)#\s*(noqa\b|type:\s*ignore\b|pyright:\s*ignore\b|pylint:\s*disable\s*=|pragma:\s*no\s+cover\b)`)
	reRustAllow     = regexp.MustCompile(`#!?\s*\[\s*allow\s*\(([^)]*)\)\s*\]`)
	reRustAllowBad  = regexp.MustCompile(`(?i)\b(warnings|dead_code|unused|unused_variables|unused_imports|unused_must_use|clippy::[a-z0-9_]+|all)\b`)
)

func analyzeSuppressions(fd diffparse.FileDiff, goASTHandled bool) []Finding {
	if fd.IsDeleted || fd.IsBinary {
		return nil
	}
	lang := DetectLanguage(fd.Path())
	var findings []Finding

	for _, h := range fd.Hunks {
		for _, l := range h.Lines {
			if l.Kind != diffparse.LineAdded {
				continue
			}
			trimmed := strings.TrimSpace(l.Content)
			if trimmed == "" {
				continue
			}

			switch lang {
			case LangGo:
				if goASTHandled {
					continue
				}
				_, comment := SplitCStyleCodeAndComment(l.Content)
				if isGoNoLintComment(strings.TrimSpace(comment)) {
					findings = append(findings, Finding{
						RuleID:   "DS101",
						Category: CategorySuppression,
						Severity: SeverityError,
						File:     fd.Path(),
						Line:     l.NewLine,
						Title:    "Go linter suppression added (//nolint)",
						Message:  fmt.Sprintf("Added Go linter suppression directive: %s", strings.TrimSpace(comment)),
						FixHint:  "Fix the linter violation instead of silencing it with //nolint.",
						Snippet:  trimmed,
					})
				}

			case LangTS, LangJS:
				_, comment := SplitCStyleCodeAndComment(l.Content)
				if m := reJSSuppression.FindString(comment); m != "" {
					findings = append(findings, Finding{
						RuleID:   "DS102",
						Category: CategorySuppression,
						Severity: SeverityError,
						File:     fd.Path(),
						Line:     l.NewLine,
						Title:    "TypeScript/JS check suppression added",
						Message:  fmt.Sprintf("Added static check suppression directive %q.", m),
						FixHint:  "Fix the underlying type or lint issue instead of suppressing the checker.",
						Snippet:  trimmed,
					})
				}

			case LangPython:
				_, comment := SplitPythonCodeAndComment(l.Content)
				if m := rePySuppression.FindString(comment); m != "" {
					findings = append(findings, Finding{
						RuleID:   "DS103",
						Category: CategorySuppression,
						Severity: SeverityError,
						File:     fd.Path(),
						Line:     l.NewLine,
						Title:    "Python check suppression added",
						Message:  fmt.Sprintf("Added Python static check suppression %q.", strings.TrimSpace(m)),
						FixHint:  "Fix the lint/typing defect directly instead of adding a suppression comment.",
						Snippet:  trimmed,
					})
				}

			case LangRust:
				code, _ := SplitCStyleCodeAndComment(l.Content)
				if matches := reRustAllow.FindStringSubmatch(code); len(matches) == 2 {
					if bad := reRustAllowBad.FindString(matches[1]); bad != "" {
						findings = append(findings, Finding{
							RuleID:   "DS104",
							Category: CategorySuppression,
							Severity: SeverityError,
							File:     fd.Path(),
							Line:     l.NewLine,
							Title:    "Rust lint suppression added (#[allow(...)])",
							Message:  fmt.Sprintf("Added Rust lint suppression attribute allowing %q.", bad),
							FixHint:  "Address the compiler or clippy warning instead of silencing it.",
							Snippet:  trimmed,
						})
					}
				}
			}
		}
	}
	return findings
}
