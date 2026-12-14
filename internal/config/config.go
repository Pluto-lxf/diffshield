package config

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"
)

const DefaultFileName = ".diffshield.yml"

// CustomRule allows repositories to add project-specific guardrails on added lines.
type CustomRule struct {
	ID          string   `yaml:"id" json:"id"`
	Severity    string   `yaml:"severity" json:"severity"`
	Title       string   `yaml:"title" json:"title"`
	Message     string   `yaml:"message" json:"message"`
	FixHint     string   `yaml:"fix_hint,omitempty" json:"fix_hint,omitempty"`
	Pattern     string   `yaml:"pattern" json:"pattern"`
	Paths       []string `yaml:"paths,omitempty" json:"paths,omitempty"`
	IgnorePaths []string `yaml:"ignore_paths,omitempty" json:"ignore_paths,omitempty"`

	compiled *regexp.Regexp
}

// Regex returns the compiled regexp for the custom rule.
func (c *CustomRule) Regex() *regexp.Regexp {
	return c.compiled
}

// Config defines repository policy for diffshield.
type Config struct {
	Version           int               `yaml:"version" json:"version"`
	FailOn            string            `yaml:"fail_on" json:"fail_on"`                       // "error" (default) or "warning"
	Strict            bool              `yaml:"strict" json:"strict"`                         // true disables inline diffshield:ignore waivers
	IncludeUntracked  bool              `yaml:"include_untracked" json:"include_untracked"`   // true scans untracked files in working-tree mode
	DisableRules      []string          `yaml:"disable_rules" json:"disable_rules"`           // rule IDs to skip
	SeverityOverrides map[string]string `yaml:"severity_overrides" json:"severity_overrides"` // rule ID -> error|warning
	IgnorePaths       []string          `yaml:"ignore_paths" json:"ignore_paths"`             // glob patterns excluded from checks
	ProtectedPaths    []string          `yaml:"protected_paths" json:"protected_paths"`       // glob patterns flagged by DS501
	CustomRules       []CustomRule      `yaml:"custom_rules" json:"custom_rules"`
}

// Default returns sensible out-of-the-box configuration.
func Default() *Config {
	return &Config{
		Version:          1,
		FailOn:           "error",
		Strict:           false,
		IncludeUntracked: true,
		IgnorePaths: []string{
			"vendor/**",
			"node_modules/**",
			"dist/**",
			"build/**",
			"**/*.min.js",
			"**/*.pb.go",
			"**/testdata/**",
		},
		SeverityOverrides: map[string]string{},
	}
}

// Load reads and strictly validates a .diffshield.yml file.
// If path is empty and the default config does not exist in repoRoot, Default() is returned.
// If an explicit path is provided and missing or malformed, an error is returned (never silently ignored).
func Load(repoRoot, explicitPath string) (*Config, string, error) {
	cfgPath := explicitPath
	if cfgPath == "" {
		candidate := filepath.Join(repoRoot, DefaultFileName)
		if _, err := os.Stat(candidate); err != nil {
			if errors.Is(err, os.ErrNotExist) {
				// Also check .diffshield.yaml
				alt := filepath.Join(repoRoot, ".diffshield.yaml")
				if _, altErr := os.Stat(alt); altErr == nil {
					cfgPath = alt
				} else {
					return Default(), "", nil
				}
			} else {
				return nil, "", fmt.Errorf("stat config %s: %w", candidate, err)
			}
		} else {
			cfgPath = candidate
		}
	}

	raw, err := os.ReadFile(cfgPath)
	if err != nil {
		return nil, "", fmt.Errorf("read config %s: %w", cfgPath, err)
	}

	cfg, err := Parse(raw)
	if err != nil {
		return nil, "", fmt.Errorf("parse config %s: %w", cfgPath, err)
	}
	return cfg, cfgPath, nil
}

// Parse unmarshals and strictly validates YAML bytes into a Config.
func Parse(raw []byte) (*Config, error) {
	cfg := Default()
	if len(bytes.TrimSpace(raw)) == 0 {
		return cfg, nil
	}

	// Track whether user explicitly specified ignore_paths so empty list clears defaults.
	var probe struct {
		IgnorePaths *[]string `yaml:"ignore_paths"`
	}
	if err := yaml.Unmarshal(raw, &probe); err != nil {
		return nil, fmt.Errorf("invalid yaml: %w", err)
	}
	if probe.IgnorePaths != nil {
		cfg.IgnorePaths = nil
	}

	dec := yaml.NewDecoder(bytes.NewReader(raw))
	dec.KnownFields(true)
	if err := dec.Decode(cfg); err != nil && !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("invalid config: %w", err)
	}
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	return cfg, nil
}

// Validate checks every field and compiles custom rule regexes.
func (c *Config) Validate() error {
	if c.Version != 0 && c.Version != 1 {
		return fmt.Errorf("unsupported config version %d (supported: 1)", c.Version)
	}
	c.FailOn = strings.ToLower(strings.TrimSpace(c.FailOn))
	if c.FailOn == "" {
		c.FailOn = "error"
	}
	if c.FailOn != "error" && c.FailOn != "warning" {
		return fmt.Errorf("invalid fail_on %q (expected \"error\" or \"warning\")", c.FailOn)
	}

	if c.SeverityOverrides == nil {
		c.SeverityOverrides = map[string]string{}
	}
	for id, sev := range c.SeverityOverrides {
		s := strings.ToLower(strings.TrimSpace(sev))
		if s != "error" && s != "warning" {
			return fmt.Errorf("invalid severity override for %s: %q (expected \"error\" or \"warning\")", id, sev)
		}
		c.SeverityOverrides[strings.ToUpper(strings.TrimSpace(id))] = s
	}

	for i, id := range c.DisableRules {
		c.DisableRules[i] = strings.ToUpper(strings.TrimSpace(id))
	}

	seenCustom := make(map[string]bool)
	for i := range c.CustomRules {
		r := &c.CustomRules[i]
		r.ID = strings.ToUpper(strings.TrimSpace(r.ID))
		if r.ID == "" {
			return fmt.Errorf("custom_rules[%d]: id is required", i)
		}
		if seenCustom[r.ID] {
			return fmt.Errorf("custom_rules[%d]: duplicate rule id %q", i, r.ID)
		}
		seenCustom[r.ID] = true

		r.Severity = strings.ToLower(strings.TrimSpace(r.Severity))
		if r.Severity == "" {
			r.Severity = "error"
		}
		if r.Severity != "error" && r.Severity != "warning" {
			return fmt.Errorf("custom_rules[%d] (%s): invalid severity %q", i, r.ID, r.Severity)
		}
		if strings.TrimSpace(r.Pattern) == "" {
			return fmt.Errorf("custom_rules[%d] (%s): pattern is required", i, r.ID)
		}
		re, err := regexp.Compile(r.Pattern)
		if err != nil {
			return fmt.Errorf("custom_rules[%d] (%s): invalid regex %q: %w", i, r.ID, r.Pattern, err)
		}
		r.compiled = re
		if strings.TrimSpace(r.Title) == "" {
			r.Title = r.ID
		}
		if strings.TrimSpace(r.Message) == "" {
			r.Message = fmt.Sprintf("Matched custom rule %s", r.ID)
		}
	}
	return nil
}

// IsRuleDisabled reports whether a rule ID is disabled in configuration.
func (c *Config) IsRuleDisabled(ruleID string) bool {
	upper := strings.ToUpper(ruleID)
	for _, id := range c.DisableRules {
		if id == upper {
			return true
		}
	}
	return false
}

// MatchesAnyGlob checks whether a slash-normalized relative file path matches any glob pattern.
// Supports `*`, `?`, and `**` (zero or more path segments).
func MatchesAnyGlob(relPath string, patterns []string) bool {
	norm := filepath.ToSlash(strings.TrimPrefix(relPath, "./"))
	for _, pat := range patterns {
		if MatchGlob(pat, norm) {
			return true
		}
	}
	return false
}

// MatchGlob matches a relative slash-separated path against a glob pattern supporting `**`.
func MatchGlob(pattern, name string) bool {
	pattern = filepath.ToSlash(strings.TrimPrefix(strings.TrimSpace(pattern), "./"))
	name = filepath.ToSlash(strings.TrimPrefix(name, "./"))
	if pattern == "" {
		return false
	}
	if !strings.Contains(pattern, "**") {
		matched, err := path.Match(pattern, name)
		return err == nil && matched
	}

	patSegs := strings.Split(pattern, "/")
	nameSegs := strings.Split(name, "/")
	return matchSegments(patSegs, nameSegs)
}

func matchSegments(patSegs, nameSegs []string) bool {
	for len(patSegs) > 0 {
		if patSegs[0] == "**" {
			// Collapse consecutive ** segments.
			for len(patSegs) > 1 && patSegs[1] == "**" {
				patSegs = patSegs[1:]
			}
			if len(patSegs) == 1 {
				return true
			}
			// Try matching zero or more path segments.
			for i := 0; i <= len(nameSegs); i++ {
				if matchSegments(patSegs[1:], nameSegs[i:]) {
					return true
				}
			}
			return false
		}
		if len(nameSegs) == 0 {
			return false
		}
		matched, err := path.Match(patSegs[0], nameSegs[0])
		if err != nil || !matched {
			return false
		}
		patSegs = patSegs[1:]
		nameSegs = nameSegs[1:]
	}
	return len(nameSegs) == 0
}

// StarterYAML returns a clean, documented `.diffshield.yml` template.
func StarterYAML() string {
	return `# diffshield configuration — https://github.com/Pluto-lxf/diffshield
version: 1

# Exit with code 1 when findings reach this severity ("error" or "warning").
fail_on: error

# Set strict: true to disallow inline "diffshield:ignore" waivers.
strict: false

# Scan newly created untracked files when checking the working tree.
include_untracked: true

# Exclude generated or vendored files from diff analysis.
ignore_paths:
  - "vendor/**"
  - "node_modules/**"
  - "dist/**"
  - "build/**"
  - "**/*.min.js"
  - "**/*.pb.go"
  - "**/testdata/**"

# Flag any change to sensitive infrastructure or policy paths (rule DS501).
# protected_paths:
#   - ".github/workflows/**"
#   - "migrations/**"
#   - "CODEOWNERS"

# Optional: disable specific built-in rules by ID (run "diffshield rules" to list all).
# disable_rules:
#   - DS502

# Optional: adjust severity ("error" or "warning") for specific rules.
# severity_overrides:
#   DS502: warning

# Optional: add repository-specific regex guardrails on added diff lines.
# custom_rules:
#   - id: CUSTOM001
#     severity: error
#     title: "No hardcoded localhost URLs in production code"
#     message: "Avoid committing hardcoded localhost endpoints outside tests."
#     pattern: 'http://(localhost|127\.0\.0\.1):[0-9]+'
#     paths: ["**/*.go", "**/*.ts"]
#     ignore_paths: ["**/*_test.go", "**/*.test.ts"]
`
}
