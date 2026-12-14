package analyzer

import (
	"path/filepath"
	"strings"
)

// Language identifies the programming or config language of a file.
type Language string

const (
	LangUnknown Language = "unknown"
	LangGo      Language = "go"
	LangJS      Language = "javascript"
	LangTS      Language = "typescript"
	LangPython  Language = "python"
	LangRust    Language = "rust"
	LangJava    Language = "java"
	LangKotlin  Language = "kotlin"
	LangYAML    Language = "yaml"
	LangJSON    Language = "json"
	LangTOML    Language = "toml"
)

// DetectLanguage infers a file's language from its path.
func DetectLanguage(relPath string) Language {
	ext := strings.ToLower(filepath.Ext(relPath))
	switch ext {
	case ".go":
		return LangGo
	case ".ts", ".tsx", ".mts", ".cts":
		return LangTS
	case ".js", ".jsx", ".mjs", ".cjs":
		return LangJS
	case ".py", ".pyi":
		return LangPython
	case ".rs":
		return LangRust
	case ".java":
		return LangJava
	case ".kt", ".kts":
		return LangKotlin
	case ".yml", ".yaml":
		return LangYAML
	case ".json", ".jsonc":
		return LangJSON
	case ".toml":
		return LangTOML
	default:
		return LangUnknown
	}
}

// IsTestFile reports whether relPath follows standard test file conventions.
func IsTestFile(relPath string) bool {
	slash := filepath.ToSlash(strings.ToLower(relPath))
	base := filepath.Base(slash)
	switch {
	case strings.HasSuffix(base, "_test.go"):
		return true
	case strings.Contains(base, ".test.") || strings.Contains(base, ".spec."):
		return true
	case strings.HasPrefix(base, "test_") && strings.HasSuffix(base, ".py"):
		return true
	case strings.HasSuffix(base, "_test.py"):
		return true
	case strings.HasSuffix(base, "test.java") || strings.HasSuffix(base, "tests.java") ||
		strings.HasSuffix(base, "test.kt") || strings.HasSuffix(base, "tests.kt"):
		return true
	case strings.HasPrefix(slash, "tests/") || strings.Contains(slash, "/tests/") ||
		strings.HasPrefix(slash, "__tests__/") || strings.Contains(slash, "/__tests__/"):
		return true
	default:
		return false
	}
}

// IsGitHubWorkflow reports whether relPath is a GitHub Actions workflow YAML file.
func IsGitHubWorkflow(relPath string) bool {
	slash := filepath.ToSlash(strings.ToLower(relPath))
	if !strings.HasPrefix(slash, ".github/workflows/") {
		return false
	}
	return strings.HasSuffix(slash, ".yml") || strings.HasSuffix(slash, ".yaml")
}

// IsLinterOrGateConfig reports whether relPath is a CI, linter, typechecker, or test config file.
func IsLinterOrGateConfig(relPath string) bool {
	slash := filepath.ToSlash(strings.ToLower(relPath))
	base := filepath.Base(slash)
	if IsGitHubWorkflow(slash) {
		return true
	}
	if base == ".diffshield.yml" || base == ".diffshield.yaml" {
		return false
	}
	prefixes := []string{
		".eslintrc", "eslint.config.", ".golangci", "golangci.",
		"tsconfig", "biome.json", "ruff.toml", ".ruff.toml",
		"pyproject.toml", "jest.config.", "vitest.config.",
		"pytest.ini", ".coveragerc", ".nycrc", "sonar-project.properties",
		"package.json", "Makefile", "makefile",
	}
	for _, p := range prefixes {
		if strings.HasPrefix(base, strings.ToLower(p)) {
			return true
		}
	}
	if strings.Contains(slash, ".gitlab-ci") || strings.Contains(slash, ".circleci/") {
		return true
	}
	return false
}

// SplitCStyleCodeAndComment separates a single line of Go/JS/TS/Rust/Java code into:
//   - codePart: code with string literals replaced by empty quotes and comments removed
//   - commentPart: any `//...` or `/*...*/` comment text on the line
//
// This avoids false positives from keywords appearing inside string literals or comments.
func SplitCStyleCodeAndComment(line string) (codePart string, commentPart string) {
	var code strings.Builder
	var comments strings.Builder
	n := len(line)
	inSingle := false
	inDouble := false
	inBacktick := false
	escaped := false

	for i := 0; i < n; i++ {
		ch := line[i]
		if inSingle {
			if escaped {
				escaped = false
				continue
			}
			if ch == '\\' {
				escaped = true
				continue
			}
			if ch == '\'' {
				inSingle = false
				code.WriteByte('\'')
			}
			continue
		}
		if inDouble {
			if escaped {
				escaped = false
				continue
			}
			if ch == '\\' {
				escaped = true
				continue
			}
			if ch == '"' {
				inDouble = false
				code.WriteByte('"')
			}
			continue
		}
		if inBacktick {
			if ch == '`' {
				inBacktick = false
				code.WriteByte('`')
			}
			continue
		}

		if ch == '/' && i+1 < n {
			if line[i+1] == '/' {
				comments.WriteString(line[i:])
				break
			}
			if line[i+1] == '*' {
				end := strings.Index(line[i+2:], "*/")
				if end >= 0 {
					comments.WriteString(line[i : i+2+end+2])
					comments.WriteByte(' ')
					i = i + 2 + end + 1
					continue
				}
				comments.WriteString(line[i:])
				break
			}
		}

		switch ch {
		case '\'':
			inSingle = true
			code.WriteByte('\'')
		case '"':
			inDouble = true
			code.WriteByte('"')
		case '`':
			inBacktick = true
			code.WriteByte('`')
		default:
			code.WriteByte(ch)
		}
	}
	return code.String(), comments.String()
}

// SplitPythonCodeAndComment separates Python code (with string contents blanked) and `# ...` comments.
func SplitPythonCodeAndComment(line string) (codePart string, commentPart string) {
	var code strings.Builder
	n := len(line)
	var quote byte
	escaped := false

	for i := 0; i < n; i++ {
		ch := line[i]
		if quote != 0 {
			if escaped {
				escaped = false
				continue
			}
			if ch == '\\' {
				escaped = true
				continue
			}
			if ch == quote {
				quote = 0
				code.WriteByte(ch)
			}
			continue
		}
		if ch == '#' {
			return code.String(), line[i:]
		}
		if ch == '\'' || ch == '"' {
			quote = ch
			code.WriteByte(ch)
			continue
		}
		code.WriteByte(ch)
	}
	return code.String(), ""
}
