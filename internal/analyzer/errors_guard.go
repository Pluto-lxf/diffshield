package analyzer

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/Pluto-lxf/diffshield/internal/diffparse"
)

var (
	reGoAllBlankAssign = regexp.MustCompile(`^\s*_(?:\s*,\s*_)+\s*=\s*[A-Za-z0-9_.]+\s*\(`)
	reGoSinkDiscard    = regexp.MustCompile(`^\s*(?:[A-Za-z0-9_]+\s*,\s*)?_\s*:?=\s*[A-Za-z0-9_.]+\.(Write|WriteString|WriteFile|Exec|ExecContext|Commit|Rollback|Save|Update|Insert|Delete|Create|Remove|RemoveAll|Unmarshal|Encode|Decode|Flush|Sync|Publish|Send)\s*\(`)
	reGoEmptyIfErr     = regexp.MustCompile(`\bif\s+[A-Za-z0-9_]*err[A-Za-z0-9_]*\s*!=\s*nil\s*\{\s*\}`)
	reGoIfErrOpen      = regexp.MustCompile(`\bif\s+[A-Za-z0-9_]*err[A-Za-z0-9_]*\s*!=\s*nil\s*\{\s*$`)

	reJSEmptyCatchInline = regexp.MustCompile(`\bcatch\s*(?:\([^)]*\))?\s*\{\s*\}`)
	reJSCatchOpen        = regexp.MustCompile(`\bcatch\s*(?:\([^)]*\))?\s*\{\s*$`)
	reJSNoopPromiseCatch = regexp.MustCompile(`\.catch\s*\(\s*(?:\([^)]*\)|[A-Za-z_$][A-Za-z0-9_$]*)\s*=>\s*(?:\{\s*\}|null|undefined|false)\s*\)`)

	rePyBareExcept     = regexp.MustCompile(`^\s*except\s*:\s*(?:pass|\.\.\.)?\s*$`)
	rePyExceptPassLine = regexp.MustCompile(`^\s*except\b[^:]*:\s*(?:pass|\.\.\.)\s*$`)
	rePyExceptHeader   = regexp.MustCompile(`^\s*except\b[^:]*:\s*$`)
	rePyPassOrEllipsis = regexp.MustCompile(`^\s*(?:pass|\.\.\.)\s*$`)
	rePySuppressBroad  = regexp.MustCompile(`\b(?:contextlib\.)?suppress\s*\(\s*(?:Base)?Exception\s*\)`)

	reRustEmptyIfLetErr = regexp.MustCompile(`\bif\s+let\s+Err\s*\([^)]*\)\s*=\s*[^\{]+\{\s*\}`)
	reRustLetDiscardIO  = regexp.MustCompile(`\blet\s+_\s*=\s*.*\.(write|write_all|flush|sync_all|remove_file|remove_dir|create_dir|execute|commit|rollback|send|save|update|delete)\s*\(`)
)

func analyzeErrorSwallows(fd diffparse.FileDiff, goASTHandled bool) []Finding {
	if fd.IsDeleted || fd.IsBinary {
		return nil
	}
	lang := DetectLanguage(fd.Path())
	var findings []Finding

	for _, h := range fd.Hunks {
		lines := h.Lines
		for i, l := range lines {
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
				code, _ := SplitCStyleCodeAndComment(l.Content)
				if reGoAllBlankAssign.MatchString(code) {
					findings = append(findings, makeGoErrFinding(fd.Path(), l.NewLine, "Blank-identifier assignment silently discards all return values including error.", trimmed))
				} else if reGoSinkDiscard.MatchString(code) && !isBenignGoLine(code) {
					findings = append(findings, makeGoErrFinding(fd.Path(), l.NewLine, "Blank identifier silently discards error from mutating/I/O call.", trimmed))
				} else if reGoEmptyIfErr.MatchString(code) {
					findings = append(findings, makeGoErrFinding(fd.Path(), l.NewLine, "Empty `if err != nil {}` block silently swallows errors.", trimmed))
				} else if reGoIfErrOpen.MatchString(code) && nextNonEmptyLineIsCloseBrace(lines, i) {
					findings = append(findings, makeGoErrFinding(fd.Path(), l.NewLine, "Empty multi-line `if err != nil {}` block silently swallows errors.", trimmed))
				}

			case LangTS, LangJS:
				code, _ := SplitCStyleCodeAndComment(l.Content)
				if reJSEmptyCatchInline.MatchString(code) {
					findings = append(findings, makeJSErrFinding(fd.Path(), l.NewLine, "Empty catch block silently swallows exceptions.", trimmed))
				} else if reJSCatchOpen.MatchString(code) && nextNonEmptyLineIsCloseBrace(lines, i) {
					findings = append(findings, makeJSErrFinding(fd.Path(), l.NewLine, "Empty multi-line catch block silently swallows exceptions.", trimmed))
				} else if reJSNoopPromiseCatch.MatchString(code) {
					findings = append(findings, makeJSErrFinding(fd.Path(), l.NewLine, "Promise `.catch()` handler silently swallows rejections.", trimmed))
				}

			case LangPython:
				code, _ := SplitPythonCodeAndComment(l.Content)
				if rePyBareExcept.MatchString(code) {
					findings = append(findings, makePyErrFinding(fd.Path(), l.NewLine, "Bare `except:` catches and hides unexpected exceptions (including KeyboardInterrupt/SystemExit).", trimmed))
				} else if rePyExceptPassLine.MatchString(code) {
					findings = append(findings, makePyErrFinding(fd.Path(), l.NewLine, "Inline `except ...: pass` silently swallows exceptions.", trimmed))
				} else if rePySuppressBroad.MatchString(code) {
					findings = append(findings, makePyErrFinding(fd.Path(), l.NewLine, "`contextlib.suppress(Exception)` broadly silences all errors.", trimmed))
				} else if rePyExceptHeader.MatchString(code) && nextPyBodyIsPass(lines, i) {
					findings = append(findings, makePyErrFinding(fd.Path(), l.NewLine, "`except` block whose body is only `pass` silently swallows exceptions.", trimmed))
				}

			case LangRust:
				code, _ := SplitCStyleCodeAndComment(l.Content)
				if reRustEmptyIfLetErr.MatchString(code) {
					findings = append(findings, Finding{
						RuleID:   "DS304",
						Category: CategoryErrors,
						Severity: SeverityWarning,
						File:     fd.Path(),
						Line:     l.NewLine,
						Title:    "Rust error silently discarded",
						Message:  "Empty `if let Err(_) = ... {}` block silently discards errors.",
						FixHint:  "Propagate with `?` or explicitly handle the Err variant.",
						Snippet:  trimmed,
					})
				} else if m := reRustLetDiscardIO.FindStringSubmatch(code); len(m) == 2 {
					findings = append(findings, Finding{
						RuleID:   "DS304",
						Category: CategoryErrors,
						Severity: SeverityWarning,
						File:     fd.Path(),
						Line:     l.NewLine,
						Title:    "Rust error silently discarded",
						Message:  fmt.Sprintf("`let _ =` silently discards Result from %s().", m[1]),
						FixHint:  "Propagate with `?` or check the Result explicitly.",
						Snippet:  trimmed,
					})
				}
			}
		}
	}

	return findings
}

func makeGoErrFinding(file string, line int, msg, snippet string) Finding {
	return Finding{
		RuleID:   "DS301",
		Category: CategoryErrors,
		Severity: SeverityError,
		File:     file,
		Line:     line,
		Title:    "Go error silently discarded",
		Message:  msg,
		FixHint:  "Check and propagate or explicitly handle the returned error.",
		Snippet:  snippet,
	}
}

func makeJSErrFinding(file string, line int, msg, snippet string) Finding {
	return Finding{
		RuleID:   "DS302",
		Category: CategoryErrors,
		Severity: SeverityError,
		File:     file,
		Line:     line,
		Title:    "JavaScript/TS exception silently swallowed",
		Message:  msg,
		FixHint:  "Handle, log, or rethrow the caught error instead of swallowing it silently.",
		Snippet:  snippet,
	}
}

func makePyErrFinding(file string, line int, msg, snippet string) Finding {
	return Finding{
		RuleID:   "DS303",
		Category: CategoryErrors,
		Severity: SeverityError,
		File:     file,
		Line:     line,
		Title:    "Python exception silently swallowed",
		Message:  msg,
		FixHint:  "Catch specific exceptions and handle or re-raise them explicitly.",
		Snippet:  snippet,
	}
}

func isBenignGoLine(code string) bool {
	return strings.Contains(code, "fmt.Print") ||
		strings.Contains(code, "sb.Write") ||
		strings.Contains(code, "buf.Write") ||
		strings.Contains(code, "builder.Write")
}

func nextNonEmptyLineIsCloseBrace(lines []diffparse.Line, idx int) bool {
	for j := idx + 1; j < len(lines) && j <= idx+4; j++ {
		if lines[j].Kind == diffparse.LineDeleted {
			continue
		}
		code, _ := SplitCStyleCodeAndComment(lines[j].Content)
		t := strings.TrimSpace(code)
		if t == "" {
			continue
		}
		return t == "}" || strings.HasPrefix(t, "} ") || strings.HasPrefix(t, "})")
	}
	return false
}

func nextPyBodyIsPass(lines []diffparse.Line, idx int) bool {
	for j := idx + 1; j < len(lines) && j <= idx+4; j++ {
		if lines[j].Kind == diffparse.LineDeleted {
			continue
		}
		code, _ := SplitPythonCodeAndComment(lines[j].Content)
		if strings.TrimSpace(code) == "" {
			continue
		}
		return rePyPassOrEllipsis.MatchString(code)
	}
	return false
}
