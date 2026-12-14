# diffshield

[![CI](https://github.com/Pluto-lxf/diffshield/actions/workflows/ci.yml/badge.svg)](https://github.com/Pluto-lxf/diffshield/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/Pluto-lxf/diffshield)](https://github.com/Pluto-lxf/diffshield/releases)
[![Go Version](https://img.shields.io/badge/Go-1.24%2B-00ADD8?logo=go)](https://go.dev/)
[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)

**轻量、本地离线运行的 Git Diff 质量门禁：在合并前拦截 Linter 屏蔽指令、测试弱化、静默吞错与 CI 阈值放水——专为现代 CI 与 AI Coding Agent 打造。**

[English](README.md) | [简体中文](README.zh-CN.md)

---

## 为什么需要 diffshield？

在高频迭代以及广泛使用 AI Coding Agent（Codex、Claude Code、Cursor、Antigravity）的仓库中，最隐蔽的线上事故往往不会让 CI 变红——而是**通过削弱门禁把 CI “糊弄成绿色”**：

- 在 diff 里悄悄塞入 `//nolint`、`@ts-ignore`、`eslint-disable`、`# type: ignore`、`#[allow(clippy::all)]`
- 通过添加 `t.Skip()`、`it.skip()`、`@pytest.mark.skip`、`assert.True(t, true)`，或**直接删掉失败的断言**来让单测通过
- 在写路径和 I/O 路径中用 `_, _ = svc.Update(...)`、空 `if err != nil {}`、空 `catch {}`、`except Exception: pass` 静默吞掉错误
- 修改 CI / 配置文件加 `continue-on-error: true`、`if: false`、降低覆盖率阈值或调高 `--max-warnings` 预算

传统 Linter 无法拦截这些问题，因为 **Linter 本身就会服从 PR 里新加的屏蔽注释和放宽后的配置**。

`diffshield` **只审计当前 Git Diff 新增变更**（支持工作区、暂存区、未跟踪新文件、PR 分支对比及标准输入管道），单二进制零外部运行依赖、毫秒级执行。对 Go 文件使用真实 AST（`go/parser` + `go/ast`），对 GitHub Actions 使用 YAML AST（`yaml.v3`），对 TS/JS/Python/Rust/Java 采用字符串与注释剥离扫描，显著降低误报。

---

## 核心特性

- **增量门禁，零历史包袱**：只检查当前 diff 引入的新问题，老仓库无需还清历史技术债即可立即接入。
- **真实 AST 分析**：Go 代码与 GitHub Actions YAML 通过语法树精准匹配，避免字符串字面量和普通注释误报。
- **自动扫描未跟踪新文件**：工作区模式下自动检查新创建但尚未 `git add` 的文件，防止 Agent 在新建文件中夹带违规代码。
- **原生 AI Agent Hook 支持**：内置 `diffshield hook --format claude-code`，命中问题时输出清晰修复指引到 `stderr` 并以退出码 `2` 阻断，倒逼 Agent 修复根因。
- **开箱即用的 GitHub Action 与 SARIF 2.1.0**：支持 PR 行内批注（`--format github`）与 GitHub Code Scanning（`--format sarif`）。
- **100% 本地离线**：纯 Go 单文件二进制，不调用外部 LLM API，不上传任何代码或遥测数据。

---

## 安装方式

### 1. 从 GitHub Releases 下载预编译二进制

前往 [Releases 页面](https://github.com/Pluto-lxf/diffshield/releases) 下载对应平台（macOS / Linux / Windows，amd64 / arm64）的压缩包解压放入 `PATH` 即可。

### 2. 通过 Go 安装

```bash
go install github.com/Pluto-lxf/diffshield/cmd/diffshield@latest
```

### 3. 源码编译

```bash
git clone https://github.com/Pluto-lxf/diffshield.git
cd diffshield
go build -o diffshield ./cmd/diffshield
```

---

## 快速上手

```bash
# 检查当前工作区（包含暂存、未暂存及未跟踪新文件）
diffshield check

# 仅检查暂存区（适合 pre-commit）
diffshield check --staged

# 对比主干分支检查 PR 变更
diffshield check --base origin/main

# 从管道读取 diff 并输出 SARIF 报告
git diff HEAD~1 | diffshield check --stdin --format sarif

# 初始化 .diffshield.yml 配置文件
diffshield init

# 查看所有内置规则
diffshield rules
```

### 退出码约定

| 退出码 | 含义 |
| ------ | ---- |
| `0`    | 检查通过（无达到 `fail_on` 阈值的告警） |
| `1`    | 发现阻断性违规（`check` 及 `hook --format generic`） |
| `2`    | 配置/参数/Git 错误（fail-closed）；或 `hook --format claude-code` 阻断信号 |

---

## 接入 GitHub Actions

在任意语言仓库中直接引用本仓库提供的 Composite Action：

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
```

---

## 接入 Claude Code / Pre-commit Hook

在项目 `.claude/settings.json` 中配置 `Stop` Hook：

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

或在 `.git/hooks/pre-commit` 中接入：

```bash
#!/usr/bin/env sh
diffshield hook --staged --format generic
```

---

## 内置规则一览

| 规则 ID | 分类 | 默认级别 | 适用语言 | 检测内容 |
| ------- | ---- | -------- | -------- | -------- |
| `DS101` | `suppressions` | `error` | Go | 新增 `//nolint` 屏蔽指令（Go AST 校验） |
| `DS102` | `suppressions` | `error` | TS / JS | 新增 `@ts-ignore`、`@ts-nocheck`、`@ts-expect-error`、`eslint-disable`、`biome-ignore`、`oxlint-disable` |
| `DS103` | `suppressions` | `error` | Python | 新增 `# noqa`、`# type: ignore`、`# pyright: ignore`、`# pylint: disable`、`# pragma: no cover` |
| `DS104` | `suppressions` | `error` | Rust | 新增 `#[allow(...)]` / `#![allow(...)]` 屏蔽 clippy/warnings/dead_code/unused |
| `DS201` | `tests` | `error` | 多语言 | 跳过或禁用测试（`t.Skip*`、`it.skip`、`@pytest.mark.skip`、`#[ignore]`、`@Disabled`） |
| `DS202` | `tests` | `error` | TS / JS | 遗留独占测试（`it.only`、`test.only`、`describe.only`、`fit`、`fdescribe`） |
| `DS203` | `tests` | `error` | 多语言 | 修改测试 hunk 时净删除断言且未添加有效替代断言 |
| `DS204` | `tests` | `error` | 多语言 | 新增永真假断言（`assert.True(t, true)`、`expect(true).toBe(true)`、`assert True`） |
| `DS301` | `errors` | `error` | Go | `_, _ = fn()`、关键写/I/O 调用丢弃 error、空 `if err != nil {}`（Go AST 校验） |
| `DS302` | `errors` | `error` | TS / JS | 空 `catch {}` 代码块（单行/多行）及空 `.catch(() => {})` |
| `DS303` | `errors` | `error` | Python | 裸 `except:`、`except ...: pass`、`contextlib.suppress(Exception)` |
| `DS304` | `errors` | `warning` | Rust | 空 `if let Err(_) = ... {}` 或 `let _ =` 丢弃写/I/O 调用返回值 |
| `DS401` | `ci` | `error` | GitHub Actions | 新增 `continue-on-error: true` 或 `if: false`（YAML AST 校验） |
| `DS402` | `ci` | `error` | 配置 / CI | 降低覆盖率下限、调高 `--max-warnings`/错误预算、关闭 TS `strict` |
| `DS403` | `ci` | `error` | Linter 配置 | 将规则降级为 `off`/`warn` 或添加到 `disable:`/`ignore:` 列表 |
| `DS501` | `guardrails` | `error` | 全部 | 修改了 `.diffshield.yml` 中配置的 `protected_paths` 受保护路径 |
| `DS502` | `guardrails` | `warning` | 多语言 | 遗留调试断点（`debugger`、`breakpoint()`、`pdb.set_trace()`、`dbg!()`、`runtime.Breakpoint()`） |

---

## 豁免注释规范

若极少数场景确实需要放行单行代码，必须在同行或上一行写明带原因的豁免注释（`--strict` 或 `strict: true` 时将完全禁止行内豁免）：

```go
// diffshield:ignore DS301 reason="关闭阶段尽力释放连接，连接已排空"
_ = conn.Close()
```

---

## 参与贡献

欢迎提交新规则、语言 AST 解析器、误报修复与生态集成 PR，详见 [CONTRIBUTING.md](CONTRIBUTING.md)。

## 开源协议

[MIT](LICENSE)
