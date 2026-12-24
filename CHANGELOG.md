# Changelog

Notable changes are listed here, in the style of [Keep a Changelog](https://keepachangelog.com/en/1.1.0/). Versions follow [Semantic Versioning](https://semver.org/).

## [Unreleased]

## [0.1.1] - 2026-12-24

### Changed

- The module path is now `github.com/hellosyed/claude-observability-stack`. Version 0.1.0 can only be installed under the old one.

## [0.1.0] - 2026-12-22

### Added

- Go module, `cos` command skeleton, and continuous integration for linting, tests with the race detector, vulnerability checks and secret scanning.
- Decision records for the design without a proxy and for Go.
- `capture` profile in the compose file that records Claude Code's raw telemetry to files.
- Scrubbed recordings of Claude Code 2.1.354's telemetry and status line input, a scrubber, and a test that fails if a fixture holds an email address, account ID, session ID or file path.
- Reference page on what Claude Code sends, and decisions on delta temporality and on dropping identity attributes.
- Local stack: OpenTelemetry Collector, Prometheus, Loki, Alertmanager and Grafana, on 127.0.0.1 only, with Grafana's admin password generated at first start. `just stack-up` starts it.
- `cos demo` replays the recorded Claude Code sessions into the stack, moved to the present.
- End-to-end tests that check the stored totals are exact, and that no identity attribute reaches Prometheus or Loki.
- `cos statusline`: a status line command for Claude Code that shows plan usage, time to reset and projected exhaustion, sends the usage to the collector as gauges, merges readings from several sessions, and never fails the status line. `--wrap` keeps an existing status line.
- Plan error budgets: Prometheus recording rules for remaining budget, sustainable rate, burn ratios and projected exhaustion, and alerts for fast and slow burns and for 80 % and 95 % use. Their promtool tests are generated from Go scenarios, so the Go and PromQL calculations are checked against each other.
- Concept page on plan limits as error budgets, with a worked example checked by a test, and a guide to sending plan alerts to a webhook.
- Four Grafana dashboards, written in Go with the Grafana Foundation SDK: plan budget, usage, sessions and tools, and value. End-to-end tests run every panel's queries through Grafana and check that each returns data.
- `cos setup`: shows, and with `--apply` makes, the change to Claude Code's settings that sends its telemetry to the stack and runs `cos statusline`, keeping an existing status line. It backs up the file first and keeps prompt logging off unless `--log-prompts` is given.
- `cos report`: today's and this week's tokens by model, cache hit ratio and API-equivalent cost, and each plan window's use, burn ratio, projected run-out and firing alerts, as text or `--json`.
- Release builds for macOS and Linux, amd64 and arm64, with checksums and an SBOM per archive. CI builds a snapshot on every push.
- `cos version` reports the module version when installed with `go install`.
- Guides: using an existing Prometheus, Loki, Grafana or Alertmanager, and adding Langfuse for conversation traces.
- `cos demo` sends made-up telemetry by default: sessions, API requests, tools, edits, commits and plan readings over the last two hours, repeatable by seed, with `--live` to keep sending. `--replay` sends the recorded sessions as before.
- `cos stack up|down|status|password`: runs the stack with only Docker installed, from the compose files, rules and dashboards the binary carries.
- Loki has a healthcheck, so starting the stack waits until Loki is ready.
- Dashboards and `cos doctor` count sessions from the Claude desktop app, which report as `claude-code-desktop`.
- `cos doctor`: checks the settings, the status line, Docker and its credential helper, each service, whether telemetry and plan readings arrive, and clock skew between this machine and Prometheus, with a fix for each problem.

[Unreleased]: https://github.com/hellosyed/claude-observability-stack/compare/v0.1.1...HEAD
[0.1.1]: https://github.com/hellosyed/claude-observability-stack/compare/v0.1.0...v0.1.1
[0.1.0]: https://github.com/hellosyed/claude-observability-stack/releases/tag/v0.1.0
