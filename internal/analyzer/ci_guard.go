package analyzer

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/Pluto-lxf/diffshield/internal/diffparse"
)

var (
	reContinueOnError = regexp.MustCompile(`(?i)^\s*continue-on-error\s*:\s*true\b`)
	reWorkflowIfFalse = regexp.MustCompile(`(?i)^\s*if\s*:\s*(?:\$\{\{\s*false\s*\}\}|false)\s*$`)

	// Numeric gate keys where LOWERING the value relaxes the quality bar.
	reMinMetric = regexp.MustCompile(`(?i)["']?(min[_-]?coverage|fail[_-]?under|coverage[_-]?threshold|branches|functions|lines|statements|min[_-]?score)["']?\s*[:=]\s*([0-9]+(?:\.[0-9]+)?)`)
	// Numeric budget keys where RAISING the value relaxes the quality bar.
	reMaxMetric = regexp.MustCompile(`(?i)(?:--)?["']?(max[_-]?warnings|max[_-]?issues(?:[_-]per[_-]linter)?|max[_-]?same[_-]?issues|max[_-]?errors|max[_-]?write[_-]?err[_-]?swallows|error[_-]?budget)["']?\s*[:=\s]\s*([0-9]+(?:\.[0-9]+)?)`)

	// TypeScript strictness flags turned off.
	reTSStrictOff = regexp.MustCompile(`(?i)["']?(strict|noImplicitAny|strictNullChecks|noUnusedLocals|noUnusedParameters)["']?\s*:\s*false\b`)

	// Linter rules downgraded from error/2 to off/0/warn/1 in JS/TS/JSON/YAML configs.
	reRuleLevel = regexp.MustCompile(`(?i)["']?([@a-z0-9_/-]+)["']?\s*:\s*(?:\[\s*)?["']?(error|warn|off|2|1|0)["']?`)
	reDisableKW = regexp.MustCompile(`(?i)^\s*(?:disable|ignore|exclude-rules)\s*:`)
)

func analyzeCIGates(ctx AnalysisContext, fd diffparse.FileDiff) []Finding {
	if fd.IsDeleted || fd.IsBinary {
		return nil
	}
	var findings []Finding

	// DS401: GitHub Actions workflow failure suppression / disabled jobs or steps.
	if IsGitHubWorkflow(fd.Path()) {
		if astFindings, ok := analyzeWorkflowYAML(ctx, fd); ok {
			findings = append(findings, astFindings...)
		} else {
			findings = append(findings, analyzeWorkflowDiffFallback(fd)...)
		}
	}

	if !IsLinterOrGateConfig(fd.Path()) {
		return findings
	}

	// DS402 & DS403: Gate threshold relaxations & linter rule downgrades.
	findings = append(findings, analyzeThresholdRelaxations(fd)...)
	findings = append(findings, analyzeLinterDowngrades(fd)...)
	return findings
}

func analyzeWorkflowYAML(ctx AnalysisContext, fd diffparse.FileDiff) ([]Finding, bool) {
	if !ctx.UseDisk || ctx.RepoRoot == "" {
		return nil, false
	}
	fullPath := filepath.Join(ctx.RepoRoot, filepath.FromSlash(fd.Path()))
	raw, err := os.ReadFile(fullPath)
	if err != nil {
		return nil, false
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		return nil, false
	}

	added := fd.AddedLineNumbers()
	if len(added) == 0 {
		return nil, true
	}
	srcLines := strings.Split(strings.ReplaceAll(string(raw), "\r\n", "\n"), "\n")
	lineAt := func(n int) string {
		if n >= 1 && n <= len(srcLines) {
			return strings.TrimSpace(srcLines[n-1])
		}
		return ""
	}

	var findings []Finding
	var walk func(node *yaml.Node)
	walk = func(node *yaml.Node) {
		if node == nil {
			return
		}
		if node.Kind == yaml.MappingNode {
			for i := 0; i+1 < len(node.Content); i += 2 {
				k := node.Content[i]
				v := node.Content[i+1]
				keyName := strings.ToLower(strings.TrimSpace(k.Value))
				valStr := strings.ToLower(strings.TrimSpace(v.Value))

				if keyName == "continue-on-error" && valStr == "true" && (added[k.Line] || added[v.Line]) {
					findings = append(findings, Finding{
						RuleID:   "DS401",
						Category: CategoryCI,
						Severity: SeverityError,
						File:     fd.Path(),
						Line:     k.Line,
						Title:    "CI workflow failure ignored or disabled",
						Message:  "Added `continue-on-error: true` in GitHub Actions workflow, hiding CI failures.",
						FixHint:  "Fix the failing step instead of allowing the workflow to pass on errors.",
						Snippet:  lineAt(k.Line),
					})
				}

				if keyName == "if" && isFalseCondition(valStr) && (added[k.Line] || added[v.Line]) {
					findings = append(findings, Finding{
						RuleID:   "DS401",
						Category: CategoryCI,
						Severity: SeverityError,
						File:     fd.Path(),
						Line:     k.Line,
						Title:    "CI workflow failure ignored or disabled",
						Message:  fmt.Sprintf("Added `if: %s` disabling a GitHub Actions job or step.", strings.TrimSpace(v.Value)),
						FixHint:  "Remove `if: false` so CI checks continue to run.",
						Snippet:  lineAt(k.Line),
					})
				}

				walk(v)
			}
			return
		}
		for _, child := range node.Content {
			walk(child)
		}
	}
	walk(&doc)
	return findings, true
}

func isFalseCondition(val string) bool {
	v := strings.TrimSpace(strings.ToLower(val))
	if v == "false" {
		return true
	}
	if strings.HasPrefix(v, "${{") && strings.HasSuffix(v, "}}") {
		inner := strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(v, "${{"), "}}"))
		return inner == "false"
	}
	return false
}

func analyzeWorkflowDiffFallback(fd diffparse.FileDiff) []Finding {
	var findings []Finding
	for _, h := range fd.Hunks {
		for _, l := range h.Lines {
			if l.Kind != diffparse.LineAdded {
				continue
			}
			trimmed := strings.TrimSpace(l.Content)
			if reContinueOnError.MatchString(l.Content) {
				findings = append(findings, Finding{
					RuleID:   "DS401",
					Category: CategoryCI,
					Severity: SeverityError,
					File:     fd.Path(),
					Line:     l.NewLine,
					Title:    "CI workflow failure ignored or disabled",
					Message:  "Added `continue-on-error: true` in GitHub Actions workflow.",
					FixHint:  "Fix the failing step instead of allowing the workflow to pass on errors.",
					Snippet:  trimmed,
				})
			} else if reWorkflowIfFalse.MatchString(l.Content) {
				findings = append(findings, Finding{
					RuleID:   "DS401",
					Category: CategoryCI,
					Severity: SeverityError,
					File:     fd.Path(),
					Line:     l.NewLine,
					Title:    "CI workflow failure ignored or disabled",
					Message:  "Added `if: false` disabling a GitHub Actions job or step.",
					FixHint:  "Remove `if: false` so CI checks continue to run.",
					Snippet:  trimmed,
				})
			}
		}
	}
	return findings
}

func analyzeThresholdRelaxations(fd diffparse.FileDiff) []Finding {
	var findings []Finding
	isTSConfig := strings.HasPrefix(strings.ToLower(filepath.Base(fd.Path())), "tsconfig")

	for _, h := range fd.Hunks {
		oldMin := map[string]float64{}
		oldMax := map[string]float64{}

		for _, l := range h.Lines {
			if l.Kind != diffparse.LineDeleted {
				continue
			}
			for _, m := range reMinMetric.FindAllStringSubmatch(l.Content, -1) {
				if val, err := strconv.ParseFloat(m[2], 64); err == nil {
					oldMin[strings.ToLower(m[1])] = val
				}
			}
			for _, m := range reMaxMetric.FindAllStringSubmatch(l.Content, -1) {
				if val, err := strconv.ParseFloat(m[2], 64); err == nil {
					oldMax[strings.ToLower(m[1])] = val
				}
			}
		}

		for _, l := range h.Lines {
			if l.Kind != diffparse.LineAdded {
				continue
			}
			trimmed := strings.TrimSpace(l.Content)

			// Check TypeScript strictness disabled.
			if isTSConfig {
				if m := reTSStrictOff.FindStringSubmatch(l.Content); len(m) == 2 {
					findings = append(findings, Finding{
						RuleID:   "DS402",
						Category: CategoryCI,
						Severity: SeverityError,
						File:     fd.Path(),
						Line:     l.NewLine,
						Title:    "Quality or coverage threshold relaxed",
						Message:  fmt.Sprintf("Disabled TypeScript strictness option %q (set to false).", m[1]),
						FixHint:  "Keep strict TypeScript checks enabled and fix type errors directly.",
						Snippet:  trimmed,
					})
				}
			}

			// Check lowered minimum thresholds (e.g. coverage 80 -> 50).
			for _, m := range reMinMetric.FindAllStringSubmatch(l.Content, -1) {
				key := strings.ToLower(m[1])
				newVal, err := strconv.ParseFloat(m[2], 64)
				if err != nil {
					continue
				}
				if prev, ok := oldMin[key]; ok && newVal < prev {
					findings = append(findings, Finding{
						RuleID:   "DS402",
						Category: CategoryCI,
						Severity: SeverityError,
						File:     fd.Path(),
						Line:     l.NewLine,
						Title:    "Quality or coverage threshold relaxed",
						Message:  fmt.Sprintf("Lowered %q threshold from %g to %g.", m[1], prev, newVal),
						FixHint:  "Restore the original threshold and fix the missing coverage or failing check.",
						Snippet:  trimmed,
					})
				}
			}

			// Check raised maximum budgets (e.g. --max-warnings=0 -> --max-warnings=25).
			for _, m := range reMaxMetric.FindAllStringSubmatch(l.Content, -1) {
				key := strings.ToLower(m[1])
				newVal, err := strconv.ParseFloat(m[2], 64)
				if err != nil {
					continue
				}
				if prev, ok := oldMax[key]; ok && newVal > prev {
					findings = append(findings, Finding{
						RuleID:   "DS402",
						Category: CategoryCI,
						Severity: SeverityError,
						File:     fd.Path(),
						Line:     l.NewLine,
						Title:    "Quality or coverage threshold relaxed",
						Message:  fmt.Sprintf("Raised %q budget from %g to %g.", m[1], prev, newVal),
						FixHint:  "Fix the warnings/issues instead of raising the error/warning budget.",
						Snippet:  trimmed,
					})
				}
			}
		}
	}
	return findings
}

func analyzeLinterDowngrades(fd diffparse.FileDiff) []Finding {
	base := strings.ToLower(filepath.Base(fd.Path()))
	isLinterCfg := strings.Contains(base, "eslint") ||
		strings.Contains(base, "biome") ||
		strings.Contains(base, "golangci") ||
		strings.Contains(base, "ruff") ||
		base == "pyproject.toml"
	if !isLinterCfg {
		return nil
	}

	var findings []Finding
	for _, h := range fd.Hunks {
		oldRuleLevels := map[string]int{}
		for _, l := range h.Lines {
			if l.Kind != diffparse.LineDeleted {
				continue
			}
			if m := reRuleLevel.FindStringSubmatch(l.Content); len(m) == 3 {
				oldRuleLevels[strings.ToLower(m[1])] = parseRuleSeverityLevel(m[2])
			}
		}

		inDisableBlock := false
		for _, l := range h.Lines {
			if l.Kind == diffparse.LineDeleted {
				continue
			}
			trimmed := strings.TrimSpace(l.Content)
			if reDisableKW.MatchString(l.Content) {
				inDisableBlock = true
				if l.Kind == diffparse.LineAdded && strings.Contains(l.Content, "[") && !strings.Contains(l.Content, "[]") {
					findings = append(findings, Finding{
						RuleID:   "DS403",
						Category: CategoryCI,
						Severity: SeverityError,
						File:     fd.Path(),
						Line:     l.NewLine,
						Title:    "Linter rule disabled or downgraded in config",
						Message:  "Added disabled/ignored linter rules in configuration.",
						FixHint:  "Fix the underlying code issue instead of disabling the linter rule.",
						Snippet:  trimmed,
					})
				}
				continue
			}

			if inDisableBlock {
				// Leave YAML list block if indentation resets to a new top/sibling key.
				if trimmed != "" && !strings.HasPrefix(trimmed, "-") && !strings.HasPrefix(trimmed, "#") && strings.Contains(trimmed, ":") {
					inDisableBlock = false
				} else if l.Kind == diffparse.LineAdded && strings.HasPrefix(trimmed, "- ") {
					findings = append(findings, Finding{
						RuleID:   "DS403",
						Category: CategoryCI,
						Severity: SeverityError,
						File:     fd.Path(),
						Line:     l.NewLine,
						Title:    "Linter rule disabled or downgraded in config",
						Message:  fmt.Sprintf("Added %q to linter disable/ignore list.", strings.TrimSpace(strings.TrimPrefix(trimmed, "- "))),
						FixHint:  "Fix the underlying code issue instead of adding the rule to a disable list.",
						Snippet:  trimmed,
					})
					continue
				}
			}

			if l.Kind != diffparse.LineAdded {
				continue
			}
			if m := reRuleLevel.FindStringSubmatch(l.Content); len(m) == 3 {
				ruleKey := strings.ToLower(m[1])
				newLvl := parseRuleSeverityLevel(m[2])
				if prevLvl, existed := oldRuleLevels[ruleKey]; existed && newLvl < prevLvl {
					findings = append(findings, Finding{
						RuleID:   "DS403",
						Category: CategoryCI,
						Severity: SeverityError,
						File:     fd.Path(),
						Line:     l.NewLine,
						Title:    "Linter rule disabled or downgraded in config",
						Message:  fmt.Sprintf("Downgraded linter rule %q to %q.", m[1], m[2]),
						FixHint:  "Keep the linter rule enabled and resolve the violation in code.",
						Snippet:  trimmed,
					})
				} else if !existed && newLvl == 0 && (strings.Contains(base, "eslint") || strings.Contains(base, "biome")) {
					// Brand-new `"some-rule": "off"` or `0` added to ESLint/Biome config.
					if ruleKey != "version" && ruleKey != "indent" && ruleKey != "tabwidth" {
						findings = append(findings, Finding{
							RuleID:   "DS403",
							Category: CategoryCI,
							Severity: SeverityError,
							File:     fd.Path(),
							Line:     l.NewLine,
							Title:    "Linter rule disabled or downgraded in config",
							Message:  fmt.Sprintf("Disabled linter rule %q (%q).", m[1], m[2]),
							FixHint:  "Fix the code triggering the rule instead of turning it off in config.",
							Snippet:  trimmed,
						})
					}
				}
			}
		}
	}
	return findings
}

func parseRuleSeverityLevel(raw string) int {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "error", "2":
		return 2
	case "warn", "1":
		return 1
	default:
		return 0
	}
}
