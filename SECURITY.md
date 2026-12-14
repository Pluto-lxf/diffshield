# Security Policy

## Privacy & Local Execution

`diffshield` runs **100% locally and offline**. It does not send your source code, diffs, git metadata, or telemetry to any external service or LLM API.

## Supported Versions

| Version | Supported |
| ------- | --------- |
| `0.1.x` | Yes       |

## Reporting a Vulnerability

If you discover a security vulnerability (for example, command injection in git invocation, path traversal, or SARIF/annotation escaping bugs), please report it privately rather than opening a public issue:

1. Use **GitHub Private Vulnerability Reporting** under the **Security** tab of this repository, or
2. Open a minimal inquiry referencing the affected version without publishing exploit payloads until a fix is released.

We aim to acknowledge reports within 72 hours and ship patched releases promptly.
