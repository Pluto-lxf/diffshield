# diffshield

[![CI](https://github.com/Pluto-lxf/diffshield/actions/workflows/ci.yml/badge.svg)](https://github.com/Pluto-lxf/diffshield/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/Pluto-lxf/diffshield)](https://github.com/Pluto-lxf/diffshield/releases)
[![Go Version](https://img.shields.io/badge/Go-1.24%2B-00ADD8?logo=go)](https://go.dev/)
[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)

**A fast, local-first Git diff quality gate that catches linter suppressions, weakened tests, silent error swallows, and relaxed CI thresholds before merge — built for CI pipelines and AI coding agents.**

[English](README.md) | [简体中文](README.zh-CN.md)

---

## Why diffshield?

When teams move fast — especially with AI coding agents (Codex, Claude Code, Cursor, Antigravity) — the most dangerous failures rarely break CI. Instead, they **make CI green by weakening the guardrails**:

- Silencing checks with `//nolint`, `@ts-ignore`, `eslint-disable`, `# type: ignore`, or `#[allow(clippy::all)]`
- Turning red tests green by adding `t.Skip()`, `it.skip()`, `@pytest.mark.skip`, `assert.True(t, true)`, or **deleting failing assertions**
- Hiding write/I/O failures behind `_, _ = svc.Update(...)`, empty `if err != nil {}`, empty `catch {}`, or `except Exception: pass`
- Relaxing quality gates via `continue-on-error: true`, `if: false`, lowered coverage thresholds, or raised `--max-warnings` budgets

Traditional linters don't catch this because **they obey the very suppressions and relaxed config files added in the PR**.

`diffshield` audits **only your git diff** (working tree, staged, untracked files, PR branch diff, or piped diff), runs offline in milliseconds as a single static binary, uses **real AST parsing** (`go/parser` for Go, `yaml.Node` for GitHub Actions workflows) plus comment/string-aware scanners for TypeScript, JavaScript, Python, Rust, and Java/Kotlin, and blocks regressions before they ever land.

```text
ERROR   DS101  internal/billing/charge.go:48
        Added Go linter suppression directive: //nolint:errcheck
        | //nolint:errcheck
        fix: Fix the linter violation instead of silencing it with //nolint.

ERROR   DS301  internal/billing/charge.go:49
        Blank-identifier assignment discards all return values (including error) from tx.Commit().
        | _, _ = tx.Commit()
        fix: Capture and handle or propagate the returned error.

ERROR   DS203  internal/billing/charge_test.go:82
        Deleted 2 test assertion(s) in this hunk without adding any replacement assertions.
        | assert.Equal(t, int64(100), got.Amount)
        fix: Keep assertions verifying expected behavior instead of deleting failing checks.

ERROR   DS402  jest.config.json:14
        Lowered "lines" threshold from 85 to 50.
        | "lines": 50,
        fix: Restore the original threshold and fix the missing coverage or failing check.

FAIL Checked 3 file(s): 4 error(s), 0 warning(s).
```

---

## Key Features

- **Diff-scoped & zero legacy noise**: Only audits newly introduced changes — adopt it on any existing repository today without fixing 10,000 historical warnings.
- **AST-accurate where it matters**: Parses real Go ASTs (`go/parser` + `go/ast`) and GitHub Actions YAML ASTs (`yaml.v3`) so keywords inside string literals or normal comments never trigger false positives.
- **Catches untracked files automatically**: Working-tree scans inspect newly created untracked files so AI agents cannot smuggle skipped tests or swallowed errors prior to `git add`.
- **Native AI Coding Agent Hook**: Built-in `diffshield hook --format claude-code` fails closed with exit code `2` + actionable `stderr` so agents fix root causes automatically.
- **Reusable GitHub Action & SARIF v2.1.0**: Drop into any repository CI for inline PR diff annotations (`--format github`) or GitHub Code Scanning (`--format sarif`).
- **100% local & offline**: Single static Go binary, zero LLM API calls, zero telemetry.

---

## Installation

### From GitHub Releases (macOS / Linux / Windows)

Download the prebuilt archive for your platform from [Releases](https://github.com/Pluto-lxf/diffshield/releases), extract `diffshield`, and place it in your `PATH`.

### With Go

```bash
go install github.com/Pluto-lxf/diffshield/cmd/diffshield@latest
```

### Build from Source

```bash
git clone https://github.com/Pluto-lxf/diffshield.git
cd diffshield
go build -o diffshield ./cmd/diffshield
```

---

## Quick Start

```bash
# 1. Check current working tree (staged + unstaged + untracked files)
diffshield check

# 2. Check staged changes only (ideal for pre-commit)
diffshield check --staged

# 3. Check a Pull Request against main
diffshield check --base origin/main

# 4. Check a piped diff and output SARIF v2.1.0
git diff HEAD~1 | diffshield check --stdin --format sarif

# 5. Generate a starter .diffshield.yml config
diffshield init

# 6. List all built-in rules
diffshield rules
```

### Exit Codes

| Code | Meaning |
| ---- | ------- |
| `0`  | Passed (no findings at or above `fail_on`) |
| `1`  | Blocking findings detected (`check` / `hook --format generic`) |
| `2`  | Runtime/config/git error (fail-closed) — or blocking finding in `hook --format claude-code` |

---

## GitHub Actions Integration

Add inline PR annotations to any repository (Go, TypeScript, Python, Rust, Java, etc.) with one step:

```yaml
name: diffshield
on:
  pull_request:

jobs:
  diffshield:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v4
        with:
          fetch-depth: 0

      - uses: Pluto-lxf/diffshield@v0.1.0
        with:
          format: github
          strict: "false"
```

To also upload SARIF results to GitHub Code Scanning:

```yaml
      - uses: Pluto-lxf/diffshield@v0.1.0
        with:
          format: github
          sarif_file: diffshield.sarif

      - uses: github/codeql-action/upload-sarif@v3
        if: always()
        with:
          sarif_file: diffshield.sarif
```

---

## AI Coding Agent Integration

### Claude Code Hook (`.claude/settings.json`)

Block Claude Code before it finishes a turn if it introduced `//nolint`, skipped tests, swallowed errors, or weakened CI gates:

```json
{
  "hooks": {
    "Stop": [
      {
        "hooks": [
          {
            "type": "command",
            "command": "diffshield hook --format claude-code"
          }
        ]
      }
    ]
  }
}
```

When a violation is found, `diffshield hook --format claude-code` writes concise fix guidance to `stderr` and exits with code `2` (Claude Code's blocking exit code), prompting the agent to resolve the root cause directly.

### Pre-commit / Codex / Generic Hook

```bash
# .git/hooks/pre-commit
#!/usr/bin/env sh
diffshield hook --staged --format generic
```

---

## Built-in Rules

Run `diffshield rules` or `diffshield rules --json` at any time to inspect the active catalog.

| ID | Category | Default | Languages | What It Catches |
| -- | -------- | ------- | --------- | --------------- |
| `DS101` | `suppressions` | `error` | Go | Newly added `//nolint` directives (AST-verified) |
| `DS102` | `suppressions` | `error` | TS / JS | `@ts-ignore`, `@ts-nocheck`, `@ts-expect-error`, `eslint-disable`, `biome-ignore`, `oxlint-disable` |
| `DS103` | `suppressions` | `error` | Python | `# noqa`, `# type: ignore`, `# pyright: ignore`, `# pylint: disable`, `# pragma: no cover` |
| `DS104` | `suppressions` | `error` | Rust | `#[allow(...)]` / `#![allow(...)]` suppressing `clippy::*`, `warnings`, `dead_code`, `unused` |
| `DS201` | `tests` | `error` | Go / TS / JS / Py / Rust / Java / Kt | Skipped or disabled tests (`t.Skip*`, `it.skip`, `@pytest.mark.skip`, `#[ignore]`, `@Disabled`) |
| `DS202` | `tests` | `error` | TS / JS | Exclusive/focused tests (`it.only`, `test.only`, `describe.only`, `fit`, `fdescribe`) |
| `DS203` | `tests` | `error` | Multi | Modified test hunks deleting assertions without adding real replacement assertions |
| `DS204` | `tests` | `error` | Go / TS / JS / Py / Rust | Tautological assertions (`assert.True(t, true)`, `expect(true).toBe(true)`, `assert True`) |
| `DS301` | `errors` | `error` | Go | `_, _ = fn()`, blank discard on mutating/I/O sinks, empty `if err != nil {}` (AST-verified) |
| `DS302` | `errors` | `error` | TS / JS | Empty `catch {}` blocks (inline or multi-line) and no-op `.catch(() => {})` |
| `DS303` | `errors` | `error` | Python | Bare `except:`, `except ...: pass`, and `contextlib.suppress(Exception)` |
| `DS304` | `errors` | `warning` | Rust | Empty `if let Err(_) = ... {}` and `let _ =` discarding write/IO calls |
| `DS401` | `ci` | `error` | GitHub Actions | `continue-on-error: true` and `if: false` / `if: ${{ false }}` (YAML AST-verified) |
| `DS402` | `ci` | `error` | Config / CI | Lowered coverage minimums, raised `--max-warnings` / error budgets, disabled TS `strict` |
| `DS403` | `ci` | `error` | Linter Config | Linter rules downgraded to `off`/`warn` or added to `disable:` / `ignore:` lists |
| `DS501` | `guardrails` | `error` | Any | Modifications to configured `protected_paths` |
| `DS502` | `guardrails` | `warning` | Go / TS / JS / Py / Rust | Leftover breakpoints (`debugger`, `breakpoint()`, `pdb.set_trace()`, `dbg!()`, `runtime.Breakpoint()`) |

---

## Configuration (`.diffshield.yml`)

Configuration is strictly validated (unknown keys fail with exit code `2` so typos never silently disable protection):

```yaml
version: 1
fail_on: error           # "error" or "warning"
strict: false            # true disables inline diffshield:ignore waivers
include_untracked: true  # scan newly created untracked files

ignore_paths:
  - "vendor/**"
  - "node_modules/**"
  - "dist/**"
  - "**/*.pb.go"
  - "**/testdata/**"

protected_paths:
  - ".github/workflows/**"
  - "migrations/**"
  - "CODEOWNERS"

disable_rules: []

severity_overrides:
  DS502: error

custom_rules:
  - id: NO_LOCALHOST
    severity: error
    title: "No hardcoded localhost URLs"
    message: "Avoid committing hardcoded localhost endpoints in production code."
    pattern: 'http://(localhost|127\.0\.0\.1):[0-9]+'
    paths: ["**/*.go", "**/*.ts"]
    ignore_paths: ["**/*_test.go", "**/*.test.ts"]
```

### Auditable Inline Waivers

When a specific line genuinely requires an exception, attach an explicit reason on the same or immediately preceding line:

```go
// diffshield:ignore DS301 reason="best-effort close during shutdown; connection already drained"
_ = conn.Close()
```

Waivers without a non-empty `reason="..."` are rejected, and `--strict` / `strict: true` disables waivers completely.

---

## Contributing

Contributions are welcome! See [CONTRIBUTING.md](CONTRIBUTING.md) for architecture notes and how to add new rules or language AST analyzers.

## License

[MIT](LICENSE)
