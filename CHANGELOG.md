# Changelog

Notable changes are listed here, in the style of [Keep a Changelog](https://keepachangelog.com/en/1.1.0/). Versions follow [Semantic Versioning](https://semver.org/).

## [Unreleased]

### Added

- Go module, `cos` command skeleton, and continuous integration for linting, tests with the race detector, vulnerability checks and secret scanning.
- Decision records for the design without a proxy and for Go.
- `capture` profile in the compose file that records Claude Code's raw telemetry to files.
- Scrubbed recordings of Claude Code 2.1.354's telemetry and status line input, a scrubber, and a test that fails if a fixture holds an email address, account ID, session ID or file path.
- Reference page on what Claude Code sends, and decisions on delta temporality and on dropping identity attributes.
