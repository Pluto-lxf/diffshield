package analyzer

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/Pluto-lxf/diffshield/internal/config"
	"github.com/Pluto-lxf/diffshield/internal/diffparse"
)

var (
	reJSDebugger   = regexp.MustCompile(`\bdebugger\s*;?`)
	rePyBreakpoint = regexp.MustCompile(`\b(?:breakpoint\s*\(|(?:i?pdb|pudb)\.set_trace\s*\()`)
	reRustDbg      = regexp.MustCompile(`\bdbg!\s*\(`)
	reGoBreakpoint = regexp.MustCompile(`\bruntime\.Breakpoint\s*\(`)
)

func analyzeProtectedPaths(ctx AnalysisContext, fd diffparse.FileDiff) []Finding {
	if ctx.Config == nil || len(ctx.Config.ProtectedPaths) == 0 {
		return nil
	}
	if !config.MatchesAnyGlob(fd.Path(), ctx.Config.ProtectedPaths) {
		return nil
	}
	lineNo := 1
	var snippet string
	for _, h := range fd.Hunks {
		for _, l := range h.Lines {
			if l.Kind == diffparse.LineAdded {
				lineNo = l.NewLine
				snippet = strings.TrimSpace(l.Content)
				break
			}
		}
		if snippet != "" {
			break
		}
	}
	return []Finding{
		{
			RuleID:   "DS501",
			Category: CategoryGuardrails,
			Severity: SeverityError,
			File:     fd.Path(),
			Line:     lineNo,
			Title:    "Protected path modified",
			Message:  fmt.Sprintf("Modified protected path %q configured in .diffshield.yml.", fd.Path()),
			FixHint:  "Confirm this change to a protected path is intentional and reviewed.",
			Snippet:  snippet,
		},
	}
}

func analyzeDebugLeftovers(fd diffparse.FileDiff, goASTHandled bool) []Finding {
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

			code := stripCodeForLang(lang, l.Content)
			var matched string
			switch lang {
			case LangJS, LangTS:
				if reJSDebugger.MatchString(code) {
					matched = "debugger"
				}
			case LangPython:
				if rePyBreakpoint.MatchString(code) {
					matched = "Python breakpoint/pdb.set_trace()"
				}
			case LangRust:
				if reRustDbg.MatchString(code) {
					matched = "dbg!()"
				}
			case LangGo:
				if !goASTHandled && reGoBreakpoint.MatchString(code) {
					matched = "runtime.Breakpoint()"
				}
			}

			if matched != "" {
				findings = append(findings, Finding{
					RuleID:   "DS502",
					Category: CategoryGuardrails,
					Severity: SeverityWarning,
					File:     fd.Path(),
					Line:     l.NewLine,
					Title:    "Debugger breakpoint leftover added",
					Message:  fmt.Sprintf("Added temporary debugging statement (%s).", matched),
					FixHint:  "Remove debugging breakpoints before committing.",
					Snippet:  trimmed,
				})
			}
		}
	}
	return findings
}

func analyzeCustomRules(ctx AnalysisContext, fd diffparse.FileDiff) []Finding {
	if ctx.Config == nil || len(ctx.Config.CustomRules) == 0 || fd.IsDeleted || fd.IsBinary {
		return nil
	}
	var findings []Finding
	for i := range ctx.Config.CustomRules {
		r := &ctx.Config.CustomRules[i]
		if r.Regex() == nil {
			continue
		}
		if len(r.Paths) > 0 && !config.MatchesAnyGlob(fd.Path(), r.Paths) {
			continue
		}
		if len(r.IgnorePaths) > 0 && config.MatchesAnyGlob(fd.Path(), r.IgnorePaths) {
			continue
		}
		for _, h := range fd.Hunks {
			for _, l := range h.Lines {
				if l.Kind != diffparse.LineAdded {
					continue
				}
				if r.Regex().MatchString(l.Content) {
					fixHint := r.FixHint
					if fixHint == "" {
						fixHint = "Resolve the violation flagged by the custom repository rule."
					}
					findings = append(findings, Finding{
						RuleID:   r.ID,
						Category: CategoryCustom,
						Severity: Severity(r.Severity),
						File:     fd.Path(),
						Line:     l.NewLine,
						Title:    r.Title,
						Message:  r.Message,
						FixHint:  fixHint,
						Snippet:  strings.TrimSpace(l.Content),
					})
				}
			}
		}
	}
	return findings
}
