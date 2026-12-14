package config

import (
	"strings"
	"testing"
)

func TestStarterYAMLValidatesCleanly(t *testing.T) {
	cfg, err := Parse([]byte(StarterYAML()))
	if err != nil {
		t.Fatalf("StarterYAML failed to parse: %v", err)
	}
	if cfg.FailOn != "error" || !cfg.IncludeUntracked || cfg.Strict {
		t.Fatalf("unexpected starter defaults: %+v", cfg)
	}
	if len(cfg.IgnorePaths) == 0 {
		t.Fatal("expected starter ignore_paths to be non-empty")
	}
}

func TestParseRejectsUnknownFieldsAndInvalidValues(t *testing.T) {
	cases := []struct {
		name string
		yaml string
		want string
	}{
		{
			name: "unknown top-level key",
			yaml: "version: 1\ntypo_option: true\n",
			want: "not found",
		},
		{
			name: "unsupported version",
			yaml: "version: 99\n",
			want: "unsupported config version",
		},
		{
			name: "invalid fail_on",
			yaml: "fail_on: critical\n",
			want: "invalid fail_on",
		},
		{
			name: "invalid severity override",
			yaml: "severity_overrides:\n  DS101: fatal\n",
			want: "invalid severity override",
		},
		{
			name: "invalid custom rule regex",
			yaml: "custom_rules:\n  - id: C1\n    pattern: \"[unclosed\"\n",
			want: "invalid regex",
		},
		{
			name: "duplicate custom rule id",
			yaml: "custom_rules:\n  - id: C1\n    pattern: foo\n  - id: c1\n    pattern: bar\n",
			want: "duplicate rule id",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Parse([]byte(tc.yaml))
			if err == nil {
				t.Fatalf("expected error containing %q, got nil", tc.want)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("expected error containing %q, got %v", tc.want, err)
			}
		})
	}
}

func TestExplicitEmptyIgnorePathsClearsDefaults(t *testing.T) {
	cfg, err := Parse([]byte("version: 1\nignore_paths: []\n"))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(cfg.IgnorePaths) != 0 {
		t.Fatalf("expected empty ignore_paths, got %v", cfg.IgnorePaths)
	}
}

func TestMatchGlob(t *testing.T) {
	cases := []struct {
		pattern string
		path    string
		want    bool
	}{
		{"vendor/**", "vendor/github.com/a/b.go", true},
		{"vendor/**", "pkg/vendor/a.go", false},
		{"**/*.pb.go", "api/v1/user.pb.go", true},
		{"**/*.pb.go", "user.pb.go", true},
		{"**/*.pb.go", "api/v1/user.go", false},
		{".github/workflows/**", ".github/workflows/ci.yml", true},
		{"**/testdata/**", "internal/foo/testdata/sample.go", true},
		{"migrations/*.sql", "migrations/001_init.sql", true},
		{"migrations/*.sql", "migrations/sub/001_init.sql", false},
	}

	for _, tc := range cases {
		got := MatchGlob(tc.pattern, tc.path)
		if got != tc.want {
			t.Errorf("MatchGlob(%q, %q) = %v, want %v", tc.pattern, tc.path, got, tc.want)
		}
	}
}
