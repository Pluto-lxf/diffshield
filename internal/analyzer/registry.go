package analyzer

// BuiltinRules lists all built-in diffshield rules in deterministic order.
func BuiltinRules() []RuleMeta {
	return []RuleMeta{
		{
			ID:              "DS101",
			Category:        CategorySuppression,
			DefaultSeverity: SeverityError,
			Languages:       []string{"go"},
			Title:           "Go linter suppression added (//nolint)",
			Description:     "Flags newly added //nolint directives that silence golangci-lint instead of fixing the underlying defect.",
			FixHint:         "Fix the linter issue directly, or document why suppression is unavoidable with a targeted linter name and review waiver.",
		},
		{
			ID:              "DS102",
			Category:        CategorySuppression,
			DefaultSeverity: SeverityError,
			Languages:       []string{"typescript", "javascript"},
			Title:           "TypeScript/JS check suppression added",
			Description:     "Flags newly added @ts-ignore, @ts-nocheck, @ts-expect-error, eslint-disable, biome-ignore, or oxlint-disable comments.",
			FixHint:         "Resolve the underlying type or lint error instead of silencing the checker.",
		},
		{
			ID:              "DS103",
			Category:        CategorySuppression,
			DefaultSeverity: SeverityError,
			Languages:       []string{"python"},
			Title:           "Python check suppression added",
			Description:     "Flags newly added # noqa, # type: ignore, # pyright: ignore, # pylint: disable, or # pragma: no cover directives.",
			FixHint:         "Fix the static analysis or typing issue directly instead of suppressing it.",
		},
		{
			ID:              "DS104",
			Category:        CategorySuppression,
			DefaultSeverity: SeverityError,
			Languages:       []string{"rust"},
			Title:           "Rust lint suppression added (#[allow(...)])",
			Description:     "Flags newly added #[allow(...)] or #![allow(...)] attributes suppressing clippy, warnings, dead_code, or unused lints.",
			FixHint:         "Fix the warning or remove dead code rather than suppressing compiler/clippy lints.",
		},
		{
			ID:              "DS201",
			Category:        CategoryTests,
			DefaultSeverity: SeverityError,
			Languages:       []string{"go", "typescript", "javascript", "python", "rust", "java", "kotlin"},
			Title:           "Test skipped or disabled",
			Description:     "Flags newly added test skip directives (t.Skip, it.skip, test.skip, @pytest.mark.skip, #[ignore], @Disabled).",
			FixHint:         "Fix the failing test or production bug instead of skipping the test.",
		},
		{
			ID:              "DS202",
			Category:        CategoryTests,
			DefaultSeverity: SeverityError,
			Languages:       []string{"typescript", "javascript"},
			Title:           "Focused/exclusive test left in diff",
			Description:     "Flags newly added it.only, test.only, describe.only, fit, or fdescribe that silently skip all other tests in a suite.",
			FixHint:         "Remove .only / fit / fdescribe so the full test suite executes.",
		},
		{
			ID:              "DS203",
			Category:        CategoryTests,
			DefaultSeverity: SeverityError,
			Languages:       []string{"go", "typescript", "javascript", "python", "rust", "java", "kotlin"},
			Title:           "Test assertions deleted without replacement",
			Description:     "Flags modified test hunks that delete assertion statements without adding any replacement assertions.",
			FixHint:         "Restore or replace the removed assertions so behavior remains verified.",
		},
		{
			ID:              "DS204",
			Category:        CategoryTests,
			DefaultSeverity: SeverityError,
			Languages:       []string{"go", "typescript", "javascript", "python", "rust"},
			Title:           "Tautological test assertion added",
			Description:     "Flags vacuous assertions that always pass (e.g. assert.True(t, true), expect(true).toBe(true), assert True).",
			FixHint:         "Assert against actual system behavior or computed outputs instead of constants.",
		},
		{
			ID:              "DS301",
			Category:        CategoryErrors,
			DefaultSeverity: SeverityError,
			Languages:       []string{"go"},
			Title:           "Go error silently discarded",
			Description:     "Flags multi-return blank discards (_, _ = ...), blank discards on error-returning write/IO calls, and empty if err != nil {} blocks.",
			FixHint:         "Check and propagate or explicitly handle the returned error.",
		},
		{
			ID:              "DS302",
			Category:        CategoryErrors,
			DefaultSeverity: SeverityError,
			Languages:       []string{"typescript", "javascript"},
			Title:           "JavaScript/TS exception silently swallowed",
			Description:     "Flags newly added empty catch blocks or no-op .catch(() => {}) promise handlers.",
			FixHint:         "Handle, log, or rethrow the caught error instead of swallowing it silently.",
		},
		{
			ID:              "DS303",
			Category:        CategoryErrors,
			DefaultSeverity: SeverityError,
			Languages:       []string{"python"},
			Title:           "Python exception silently swallowed",
			Description:     "Flags bare except:, except ...: pass, or contextlib.suppress(Exception) added in the diff.",
			FixHint:         "Catch specific exceptions and handle or re-raise them explicitly.",
		},
		{
			ID:              "DS304",
			Category:        CategoryErrors,
			DefaultSeverity: SeverityWarning,
			Languages:       []string{"rust"},
			Title:           "Rust error silently discarded",
			Description:     "Flags empty `if let Err(_) = ... {}` blocks or `let _ =` discarding mutating/IO calls.",
			FixHint:         "Propagate with `?` or handle the Err variant explicitly.",
		},
		{
			ID:              "DS401",
			Category:        CategoryCI,
			DefaultSeverity: SeverityError,
			Languages:       []string{"yaml"},
			Title:           "CI workflow failure ignored or disabled",
			Description:     "Flags newly added continue-on-error: true or if: false in GitHub Actions workflow files.",
			FixHint:         "Fix the failing CI step instead of ignoring its failure status.",
		},
		{
			ID:              "DS402",
			Category:        CategoryCI,
			DefaultSeverity: SeverityError,
			Languages:       []string{"yaml", "json", "toml"},
			Title:           "Quality or coverage threshold relaxed",
			Description:     "Flags lowered coverage/quality minimums, raised warning/error budgets, or disabled TypeScript strict flags.",
			FixHint:         "Keep quality thresholds intact and resolve the underlying failures instead.",
		},
		{
			ID:              "DS403",
			Category:        CategoryCI,
			DefaultSeverity: SeverityError,
			Languages:       []string{"yaml", "json", "toml", "javascript", "typescript"},
			Title:           "Linter rule disabled or downgraded in config",
			Description:     "Flags linter rules downgraded from error to off/warn or added to disable/ignore lists in linter configs.",
			FixHint:         "Fix the code triggering the rule instead of turning the rule off in config.",
		},
		{
			ID:              "DS501",
			Category:        CategoryGuardrails,
			DefaultSeverity: SeverityError,
			Languages:       []string{"any"},
			Title:           "Protected path modified",
			Description:     "Flags modifications to files matching protected_paths configured in .diffshield.yml.",
			FixHint:         "Confirm this change to a protected path is intentional and explicitly reviewed.",
		},
		{
			ID:              "DS502",
			Category:        CategoryGuardrails,
			DefaultSeverity: SeverityWarning,
			Languages:       []string{"go", "typescript", "javascript", "python", "rust"},
			Title:           "Debugger breakpoint leftover added",
			Description:     "Flags debugger;, breakpoint(), pdb.set_trace(), dbg!(), or runtime.Breakpoint() added in the diff.",
			FixHint:         "Remove temporary debugging breakpoints before committing.",
		},
	}
}

// RuleIndex returns a lookup map from rule ID to RuleMeta.
func RuleIndex() map[string]RuleMeta {
	rules := BuiltinRules()
	m := make(map[string]RuleMeta, len(rules))
	for _, r := range rules {
		m[r.ID] = r
	}
	return m
}
