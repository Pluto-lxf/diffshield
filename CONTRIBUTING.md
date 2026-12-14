# Contributing to diffshield

Contributions are welcome — especially new high-signal rules, language AST parsers, false-positive fixes, and agent/CI integrations.

## Design Principles

1. **Diff-scoped by design**: `diffshield` audits *newly introduced* regressions rather than nagging about legacy debt.
2. **High signal over noisy linting**: Every rule must target a real failure mode (silenced checks, weakened tests, swallowed errors, relaxed CI gates) and include explicit false-positive tests (strings, comments, legitimate refactors).
3. **Fail closed, never silently pass**: Invalid configs, missing git refs, or malformed diffs must return exit code `2`.
4. **Fast and dependency-light**: Keep startup instant and external dependencies minimal.

## Local Development

Requirements: Go 1.24+ and `git`.

```bash
# Run all tests with race detector and coverage
go test -race -cover ./...

# Run go vet
go vet ./...

# Build binary and self-check
go build -o ./diffshield ./cmd/diffshield
./diffshield check --strict
```

## Architecture Overview

- `internal/diffparse`: Streaming unified-diff parser (renames, binary detection, exact line tracking, large diffs).
- `internal/gitutil`: Git diff collection (`working`, `staged`, `unstaged`, `--base`, `--range`, plus untracked files).
- `internal/config`: Strict `.diffshield.yml` loader (`KnownFields(true)`), `**` glob matcher, and custom rule compiler.
- `internal/analyzer`: Built-in rule registry (`DS101`–`DS502`), Go AST analyzer (`go/parser`), YAML AST analyzer (`yaml.Node`), multi-language scanners, and waiver/dedup engine.
- `internal/report`: `text`, `json`, `sarif` (v2.1.0), and `github` workflow annotation formatters.
- `internal/cli`: `check`, `hook`, `init`, `rules`, and `version` subcommands.

## Adding a New Rule

1. Register metadata in `internal/analyzer/registry.go` with the next available rule ID in the appropriate category (`DS1xx` suppressions, `DS2xx` tests, `DS3xx` error handling, `DS4xx` CI/config gates, `DS5xx` guardrails).
2. Implement detection in the matching analyzer file (prefer AST parsing when available, and always strip strings/comments for line-level scanners).
3. Add both **true-positive** and **false-positive** test cases in `internal/analyzer/analyzer_test.go`.
4. Update the rule table in `README.md` and `README.zh-CN.md`.
5. Verify `go test -race ./...` and `./diffshield check --strict` both pass cleanly.
