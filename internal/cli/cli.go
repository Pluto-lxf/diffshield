package cli

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/Pluto-lxf/diffshield/internal/analyzer"
	"github.com/Pluto-lxf/diffshield/internal/config"
	"github.com/Pluto-lxf/diffshield/internal/diffparse"
	"github.com/Pluto-lxf/diffshield/internal/gitutil"
	"github.com/Pluto-lxf/diffshield/internal/report"
)

// Build metadata injected via -ldflags at release time.
var (
	Version = "dev"
	Commit  = "none"
	Date    = "unknown"
)

// Run executes the diffshield CLI and returns a process exit code:
//
//	0 — passed with no blocking findings
//	1 — blocking findings detected (or 2 in claude-code hook mode)
//	2 — configuration, git, flag, or runtime error
func Run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		printRootUsage(stdout)
		return 0
	}

	switch args[0] {
	case "check":
		return runCheck(args[1:], stdin, stdout, stderr)
	case "hook":
		return runHook(args[1:], stdin, stdout, stderr)
	case "init":
		return runInit(args[1:], stdout, stderr)
	case "rules":
		return runRules(args[1:], stdout, stderr)
	case "version", "-v", "--version":
		if _, err := fmt.Fprintf(stdout, "diffshield %s (commit %s, built %s)\n", Version, Commit, Date); err != nil {
			return 2
		}
		return 0
	case "help", "-h", "--help":
		printRootUsage(stdout)
		return 0
	default:
		writeStderr(stderr, "diffshield: unknown command %q\n\n", args[0])
		printRootUsage(stderr)
		return 2
	}
}

func runCheck(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("check", flag.ContinueOnError)
	fs.SetOutput(stderr)

	var (
		staged      bool
		unstaged    bool
		baseRef     string
		diffRange   string
		fromStdin   bool
		configPath  string
		format      string
		failOn      string
		strict      bool
		noUntracked bool
		noColor     bool
		quiet       bool
		dir         string
	)

	fs.BoolVar(&staged, "staged", false, "Inspect staged changes (git diff --cached)")
	fs.BoolVar(&unstaged, "unstaged", false, "Inspect unstaged working-tree changes only")
	fs.StringVar(&baseRef, "base", "", "Base git ref for PR diff (uses <base>...HEAD)")
	fs.StringVar(&diffRange, "range", "", "Explicit git diff range (e.g. main..HEAD or HEAD~1..HEAD)")
	fs.BoolVar(&fromStdin, "stdin", false, "Read unified diff from standard input")
	fs.StringVar(&configPath, "config", "", "Path to .diffshield.yml config file")
	fs.StringVar(&format, "format", "text", "Output format: text, json, sarif, github")
	fs.StringVar(&failOn, "fail-on", "", "Override fail threshold: error or warning")
	fs.BoolVar(&strict, "strict", false, "Disallow inline diffshield:ignore waivers")
	fs.BoolVar(&noUntracked, "no-untracked", false, "Skip scanning untracked files in working-tree mode")
	fs.BoolVar(&noColor, "no-color", false, "Disable ANSI terminal colors")
	fs.BoolVar(&quiet, "quiet", false, "Suppress output when no findings are reported")
	fs.StringVar(&dir, "dir", "", "Target git repository directory (defaults to current directory)")

	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}

	if err := validateCheckFlags(staged, unstaged, baseRef, diffRange, fromStdin, format, failOn); err != nil {
		writeStderr(stderr, "diffshield check: %v\n", err)
		return 2
	}

	res, cfg, err := executeAnalysis(analysisParams{
		Dir:         dir,
		Staged:      staged,
		Unstaged:    unstaged,
		BaseRef:     baseRef,
		DiffRange:   diffRange,
		FromStdin:   fromStdin,
		ConfigPath:  configPath,
		FailOn:      failOn,
		Strict:      strict,
		NoUntracked: noUntracked,
		Stdin:       stdin,
	})
	if err != nil {
		writeStderr(stderr, "diffshield check: %v\n", err)
		return 2
	}

	if err := writeReport(stdout, format, res, !noColor && shouldUseColor(stdout), quiet); err != nil {
		writeStderr(stderr, "diffshield check: write output: %v\n", err)
		return 2
	}

	if res.ShouldFail(cfg.FailOn) {
		return 1
	}
	return 0
}

func runHook(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("hook", flag.ContinueOnError)
	fs.SetOutput(stderr)

	var (
		format      string
		staged      bool
		configPath  string
		failOn      string
		strict      bool
		noUntracked bool
		dir         string
	)

	fs.StringVar(&format, "format", "claude-code", "Hook protocol: claude-code (exit 2 + stderr on block) or generic (exit 1)")
	fs.BoolVar(&staged, "staged", false, "Check only staged changes instead of full working tree")
	fs.StringVar(&configPath, "config", "", "Path to .diffshield.yml config file")
	fs.StringVar(&failOn, "fail-on", "", "Override fail threshold: error or warning")
	fs.BoolVar(&strict, "strict", false, "Disallow inline diffshield:ignore waivers")
	fs.BoolVar(&noUntracked, "no-untracked", false, "Skip scanning untracked files")
	fs.StringVar(&dir, "dir", "", "Target git repository directory")

	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}

	format = strings.ToLower(strings.TrimSpace(format))
	if format != "claude-code" && format != "generic" {
		writeStderr(stderr, "diffshield hook: invalid --format %q (expected claude-code or generic)\n", format)
		return 2
	}
	if failOn != "" && failOn != "error" && failOn != "warning" {
		writeStderr(stderr, "diffshield hook: invalid --fail-on %q (expected error or warning)\n", failOn)
		return 2
	}

	res, cfg, err := executeAnalysis(analysisParams{
		Dir:         dir,
		Staged:      staged,
		ConfigPath:  configPath,
		FailOn:      failOn,
		Strict:      strict,
		NoUntracked: noUntracked,
		Stdin:       stdin,
	})
	if err != nil {
		writeStderr(stderr, "diffshield hook error (fail-closed): %v\n", err)
		return 2
	}

	if !res.ShouldFail(cfg.FailOn) {
		return 0
	}

	if format == "claude-code" {
		// Claude Code treats exit code 2 as a hard block and feeds stderr back to the agent.
		writeStderr(stderr, "diffshield blocked this change (%d error(s), %d warning(s)). Fix the root cause instead of silencing checks or swallowing errors:\n\n",
			res.Summary.Errors, res.Summary.Warnings)
		if err := report.WriteText(stderr, res, report.TextOptions{Color: false}); err != nil {
			writeStderr(stderr, "diffshield hook: failed to format report: %v\n", err)
		}
		return 2
	}

	if err := report.WriteText(stdout, res, report.TextOptions{Color: false}); err != nil {
		writeStderr(stderr, "diffshield hook: failed to format report: %v\n", err)
		return 2
	}
	return 1
}

func runInit(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("init", flag.ContinueOnError)
	fs.SetOutput(stderr)

	var (
		force bool
		dir   string
	)
	fs.BoolVar(&force, "force", false, "Overwrite existing .diffshield.yml")
	fs.StringVar(&dir, "dir", ".", "Directory where .diffshield.yml will be created")

	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}

	target := filepath.Join(dir, config.DefaultFileName)
	if !force {
		if _, err := os.Stat(target); err == nil {
			writeStderr(stderr, "diffshield init: %s already exists (use --force to overwrite)\n", target)
			return 2
		}
	}

	if err := os.WriteFile(target, []byte(config.StarterYAML()), 0o644); err != nil {
		writeStderr(stderr, "diffshield init: write %s: %v\n", target, err)
		return 2
	}

	if _, err := fmt.Fprintf(stdout, "Created %s\n\nNext steps:\n  1. Run locally:        diffshield check\n  2. Run in PR CI:       diffshield check --base origin/main --format github\n  3. Claude Code hook:   diffshield hook --format claude-code\n", target); err != nil {
		return 2
	}
	return 0
}

func runRules(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("rules", flag.ContinueOnError)
	fs.SetOutput(stderr)

	var asJSON bool
	fs.BoolVar(&asJSON, "json", false, "Output rules in JSON format")

	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}

	rules := analyzer.BuiltinRules()
	if asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(rules); err != nil {
			writeStderr(stderr, "diffshield rules: %v\n", err)
			return 2
		}
		return 0
	}

	if _, err := fmt.Fprintf(stdout, "%-7s %-12s %-8s %s\n", "ID", "CATEGORY", "SEVERITY", "TITLE"); err != nil {
		return 2
	}
	if _, err := fmt.Fprintf(stdout, "%-7s %-12s %-8s %s\n", "-------", "------------", "--------", "--------------------------------------------------"); err != nil {
		return 2
	}
	for _, r := range rules {
		if _, err := fmt.Fprintf(stdout, "%-7s %-12s %-8s %s\n", r.ID, r.Category, r.DefaultSeverity, r.Title); err != nil {
			return 2
		}
	}
	return 0
}

type analysisParams struct {
	Dir         string
	Staged      bool
	Unstaged    bool
	BaseRef     string
	DiffRange   string
	FromStdin   bool
	ConfigPath  string
	FailOn      string
	Strict      bool
	NoUntracked bool
	Stdin       io.Reader
}

func executeAnalysis(p analysisParams) (analyzer.Result, *config.Config, error) {
	var (
		files    []diffparse.FileDiff
		repoRoot string
		useDisk  bool
		err      error
	)

	if p.FromStdin {
		cwd := p.Dir
		if cwd == "" {
			cwd, err = os.Getwd()
			if err != nil {
				return analyzer.Result{}, nil, fmt.Errorf("resolve working directory: %w", err)
			}
		}
		repoRoot = cwd
		files, err = diffparse.Parse(p.Stdin)
		if err != nil {
			return analyzer.Result{}, nil, fmt.Errorf("parse stdin diff: %w", err)
		}
		useDisk = false
	} else {
		mode := gitutil.ModeWorking
		switch {
		case p.DiffRange != "" || p.BaseRef != "":
			mode = gitutil.ModeRange
		case p.Staged:
			mode = gitutil.ModeStaged
		case p.Unstaged:
			mode = gitutil.ModeUnstaged
		}

		// Resolve repo root first so we can load .diffshield.yml (which controls include_untracked).
		repoRoot, err = gitutil.RepoRoot(p.Dir)
		if err != nil {
			return analyzer.Result{}, nil, err
		}
		cfg, _, cfgErr := config.Load(repoRoot, p.ConfigPath)
		if cfgErr != nil {
			return analyzer.Result{}, nil, cfgErr
		}
		applyFlagOverrides(cfg, p.FailOn, p.Strict, p.NoUntracked)

		files, repoRoot, err = gitutil.CollectDiff(gitutil.Options{
			Dir:              repoRoot,
			Mode:             mode,
			Base:             p.BaseRef,
			Range:            p.DiffRange,
			IncludeUntracked: cfg.IncludeUntracked,
		})
		if err != nil {
			return analyzer.Result{}, nil, err
		}
		// Only use on-disk AST parsing when the diff reflects current working-tree files.
		useDisk = (mode == gitutil.ModeWorking || mode == gitutil.ModeUnstaged || p.BaseRef != "")
		res := analyzer.Analyze(analyzer.AnalysisContext{
			RepoRoot: repoRoot,
			Config:   cfg,
			UseDisk:  useDisk,
		}, files)
		return res, cfg, nil
	}

	cfg, _, err := config.Load(repoRoot, p.ConfigPath)
	if err != nil {
		return analyzer.Result{}, nil, err
	}
	applyFlagOverrides(cfg, p.FailOn, p.Strict, p.NoUntracked)

	res := analyzer.Analyze(analyzer.AnalysisContext{
		RepoRoot: repoRoot,
		Config:   cfg,
		UseDisk:  useDisk,
	}, files)
	return res, cfg, nil
}

func applyFlagOverrides(cfg *config.Config, failOn string, strict, noUntracked bool) {
	if failOn != "" {
		cfg.FailOn = failOn
	}
	if strict {
		cfg.Strict = true
	}
	if noUntracked {
		cfg.IncludeUntracked = false
	}
}

func validateCheckFlags(staged, unstaged bool, baseRef, diffRange string, fromStdin bool, format, failOn string) error {
	modeCount := 0
	if staged {
		modeCount++
	}
	if unstaged {
		modeCount++
	}
	if baseRef != "" {
		modeCount++
	}
	if diffRange != "" {
		modeCount++
	}
	if fromStdin {
		modeCount++
	}
	if modeCount > 1 {
		return errors.New("flags --staged, --unstaged, --base, --range, and --stdin are mutually exclusive")
	}

	switch strings.ToLower(strings.TrimSpace(format)) {
	case "text", "json", "sarif", "github":
	default:
		return fmt.Errorf("invalid --format %q (expected text, json, sarif, or github)", format)
	}

	if failOn != "" && failOn != "error" && failOn != "warning" {
		return fmt.Errorf("invalid --fail-on %q (expected error or warning)", failOn)
	}
	return nil
}

func writeReport(w io.Writer, format string, res analyzer.Result, color, quiet bool) error {
	switch strings.ToLower(strings.TrimSpace(format)) {
	case "text":
		return report.WriteText(w, res, report.TextOptions{Color: color, Quiet: quiet})
	case "json":
		return report.WriteJSON(w, res)
	case "sarif":
		return report.WriteSARIF(w, res, Version)
	case "github":
		return report.WriteGitHubAnnotations(w, res)
	default:
		return fmt.Errorf("unsupported format %q", format)
	}
}

func shouldUseColor(w io.Writer) bool {
	if os.Getenv("NO_COLOR") != "" || os.Getenv("TERM") == "dumb" {
		return false
	}
	f, ok := w.(*os.File)
	if !ok {
		return false
	}
	fi, err := f.Stat()
	if err != nil {
		return false
	}
	return (fi.Mode() & os.ModeCharDevice) != 0
}

func writeStderr(w io.Writer, format string, args ...any) {
	_, err := fmt.Fprintf(w, format, args...)
	if err != nil {
		return
	}
}

func printRootUsage(w io.Writer) {
	_, err := fmt.Fprint(w, `diffshield — Git diff quality gate against silent failures, test weakening, and CI gaming

Usage:
  diffshield <command> [flags]

Commands:
  check      Inspect a git diff (working tree, staged, PR base, range, or stdin)
  hook       Run as a fail-closed hook for AI coding agents (Claude Code, Codex, pre-commit)
  init       Generate a starter .diffshield.yml configuration file
  rules      List all built-in rules and severities
  version    Show version and build metadata

Examples:
  diffshield check
  diffshield check --staged
  diffshield check --base origin/main --format github
  git diff HEAD~1 | diffshield check --stdin --format sarif
  diffshield hook --format claude-code

Run "diffshield <command> --help" for command-specific flags.
`)
	if err != nil {
		return
	}
}
