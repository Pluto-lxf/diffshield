package analyzer

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/Pluto-lxf/diffshield/internal/diffparse"
)

var (
	reGoSkip        = regexp.MustCompile(`\b[A-Za-z_][A-Za-z0-9_]*\.(Skip|Skipf|SkipNow)\s*\(`)
	reJSSkip        = regexp.MustCompile(`\b(?:it|test|describe|context|suite)\.(skip|todo)\s*\(|\b(?:xit|xtest|xdescribe)\s*\(`)
	reJSOnly        = regexp.MustCompile(`\b(?:it|test|describe|context|suite)\.only\s*\(|\b(?:fit|fdescribe)\s*\(`)
	rePySkip        = regexp.MustCompile(`@(?:pytest\.mark\.(?:skip|skipif|xfail)|unittest\.skip(?:If|Unless)?)\b|\bpytest\.skip\s*\(`)
	reRustIgnore    = regexp.MustCompile(`#\[\s*ignore\b`)
	reJavaDisabled  = regexp.MustCompile(`@(?:Disabled|Ignore)\b`)
	reGoTautology   = regexp.MustCompile(`\b(?:assert|require)\.(?:True\s*\([^,]+,\s*true\s*\)|False\s*\([^,]+,\s*false\s*\)|Equal\s*\([^,]+,\s*(true\s*,\s*true|false\s*,\s*false|1\s*,\s*1|0\s*,\s*0|""\s*,\s*"")\s*\))`)
	reJSTautology   = regexp.MustCompile(`\bexpect\s*\(\s*(?:true|1|0|"[^"]*"|'[^']*')\s*\)\s*\.\s*(?:toBe|toEqual|toStrictEqual)\s*\(\s*(?:true|1|0|"[^"]*"|'[^']*')\s*\)|\bexpect\s*\(\s*true\s*\)\s*\.\s*toBeTruthy\s*\(\s*\)`)
	rePyTautology   = regexp.MustCompile(`^\s*assert\s+(?:True|1\s*==\s*1|0\s*==\s*0|True\s+is\s+True)\s*(?:#.*)?$`)
	reRustTautology = regexp.MustCompile(`\bassert!\s*\(\s*true\s*\)|\bassert_eq!\s*\(\s*(?:1\s*,\s*1|0\s*,\s*0|true\s*,\s*true)\s*\)`)

	// High-signal assertion detectors used for DS203 (net assertion deletion in modified test hunks).
	reGoAssert   = regexp.MustCompile(`\b(?:assert|require)\.[A-Z][A-Za-z0-9_]*\s*\(|\b[a-zA-Z_][a-zA-Z0-9_]*\.(?:Error|Errorf|Fatal|Fatalf|Fail|FailNow)\s*\(`)
	reJSAssert   = regexp.MustCompile(`\bexpect\s*\(|\bassert(?:\.[A-Za-z0-9_]+)?\s*\(`)
	rePyAssert   = regexp.MustCompile(`^\s*assert\b|\bself\.assert[A-Z][A-Za-z0-9_]*\s*\(|\bpytest\.raises\s*\(`)
	reRustAssert = regexp.MustCompile(`\bassert(?:_eq|_ne|_matches)?!\s*\(`)
	reJavaAssert = regexp.MustCompile(`\bassert[A-Z][A-Za-z0-9_]*\s*\(|\bAssert\.[A-Za-z0-9_]+\s*\(|\bverify\s*\(`)
)

func analyzeTestIntegrity(fd diffparse.FileDiff, goASTHandled bool) []Finding {
	if fd.IsDeleted || fd.IsBinary {
		return nil
	}
	lang := DetectLanguage(fd.Path())
	isTest := IsTestFile(fd.Path())
	var findings []Finding

	for _, h := range fd.Hunks {
		deletedAsserts := 0
		addedAsserts := 0
		firstDeletedAssertLine := h.NewStart
		var firstDeletedSnippet string

		for _, l := range h.Lines {
			if l.Kind == diffparse.LineDeleted && isTest {
				if isAssertionLine(lang, l.Content) {
					deletedAsserts++
					if firstDeletedSnippet == "" {
						firstDeletedSnippet = strings.TrimSpace(l.Content)
					}
				}
				continue
			}
			if l.Kind != diffparse.LineAdded {
				continue
			}

			trimmed := strings.TrimSpace(l.Content)
			if trimmed == "" {
				continue
			}

			code := stripCodeForLang(lang, l.Content)

			// DS204: Tautological assertions (evaluated before counting addedAsserts so fake asserts
			// cannot mask deleted real assertions in DS203 in either AST or diff-only mode).
			tautological := false
			emitDS204 := false
			if isTest {
				switch lang {
				case LangGo:
					if reGoTautology.MatchString(code) {
						tautological = true
						emitDS204 = !goASTHandled
					}
				case LangTS, LangJS:
					if reJSTautology.MatchString(code) {
						tautological = true
						emitDS204 = true
					}
				case LangPython:
					if rePyTautology.MatchString(l.Content) {
						tautological = true
						emitDS204 = true
					}
				case LangRust:
					if reRustTautology.MatchString(code) {
						tautological = true
						emitDS204 = true
					}
				}
				if emitDS204 {
					findings = append(findings, Finding{
						RuleID:   "DS204",
						Category: CategoryTests,
						Severity: SeverityError,
						File:     fd.Path(),
						Line:     l.NewLine,
						Title:    "Tautological test assertion added",
						Message:  "Added a vacuous assertion that always evaluates to true.",
						FixHint:  "Assert against actual behavior or computed output instead of a constant.",
						Snippet:  trimmed,
					})
				}
			}

			if isTest && !tautological && isAssertionLine(lang, l.Content) {
				addedAsserts++
			}

			// DS201: Skipped / disabled tests
			switch lang {
			case LangGo:
				if isTest && !goASTHandled && reGoSkip.MatchString(code) {
					findings = append(findings, makeSkipFinding(fd.Path(), l.NewLine, "Added Go test skip call (t.Skip*).", trimmed))
				}
			case LangTS, LangJS:
				if isTest && reJSSkip.MatchString(code) {
					findings = append(findings, makeSkipFinding(fd.Path(), l.NewLine, "Added skipped/disabled JS/TS test.", trimmed))
				}
				// DS202: Focused / exclusive tests (flag even outside strict filename convention in JS/TS test suites)
				if isTest && reJSOnly.MatchString(code) {
					findings = append(findings, Finding{
						RuleID:   "DS202",
						Category: CategoryTests,
						Severity: SeverityError,
						File:     fd.Path(),
						Line:     l.NewLine,
						Title:    "Focused/exclusive test left in diff",
						Message:  "Added exclusive test modifier (.only / fit / fdescribe) that skips all sibling tests.",
						FixHint:  "Remove .only / fit / fdescribe so the entire test suite runs.",
						Snippet:  trimmed,
					})
				}
			case LangPython:
				if isTest && rePySkip.MatchString(code) {
					findings = append(findings, makeSkipFinding(fd.Path(), l.NewLine, "Added Python test skip/xfail directive.", trimmed))
				}
			case LangRust:
				if reRustIgnore.MatchString(code) {
					findings = append(findings, makeSkipFinding(fd.Path(), l.NewLine, "Added #[ignore] attribute disabling a Rust test.", trimmed))
				}
			case LangJava, LangKotlin:
				if isTest && reJavaDisabled.MatchString(code) {
					findings = append(findings, makeSkipFinding(fd.Path(), l.NewLine, "Added @Disabled / @Ignore annotation skipping a test.", trimmed))
				}
			}
		}

		// DS203: Net assertion deletion in modified (non-new) test file hunk.
		// Require addedAsserts == 0 so refactoring assertions (e.g. assert -> require) never triggers false positives.
		if isTest && !fd.IsNew && deletedAsserts > 0 && addedAsserts == 0 {
			lineNo := firstDeletedAssertLine
			if lineNo <= 0 {
				lineNo = 1
			}
			findings = append(findings, Finding{
				RuleID:   "DS203",
				Category: CategoryTests,
				Severity: SeverityError,
				File:     fd.Path(),
				Line:     lineNo,
				Title:    "Test assertions deleted without replacement",
				Message:  fmt.Sprintf("Deleted %d test assertion(s) in this hunk without adding any replacement assertions.", deletedAsserts),
				FixHint:  "Keep assertions verifying expected behavior instead of deleting failing checks.",
				Snippet:  firstDeletedSnippet,
			})
		}
	}

	return findings
}

func makeSkipFinding(file string, line int, msg, snippet string) Finding {
	return Finding{
		RuleID:   "DS201",
		Category: CategoryTests,
		Severity: SeverityError,
		File:     file,
		Line:     line,
		Title:    "Test skipped or disabled",
		Message:  msg,
		FixHint:  "Fix the failing test or underlying bug instead of skipping the test.",
		Snippet:  snippet,
	}
}

func stripCodeForLang(lang Language, line string) string {
	switch lang {
	case LangPython:
		code, _ := SplitPythonCodeAndComment(line)
		return code
	default:
		code, _ := SplitCStyleCodeAndComment(line)
		return code
	}
}

func isAssertionLine(lang Language, line string) bool {
	code := stripCodeForLang(lang, line)
	switch lang {
	case LangGo:
		return reGoAssert.MatchString(code)
	case LangTS, LangJS:
		return reJSAssert.MatchString(code)
	case LangPython:
		return rePyAssert.MatchString(code)
	case LangRust:
		return reRustAssert.MatchString(code)
	case LangJava, LangKotlin:
		return reJavaAssert.MatchString(code)
	default:
		return false
	}
}
