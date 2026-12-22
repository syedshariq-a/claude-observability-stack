# 0002: Go for the `cos` binary

Status: accepted, 2026-12-22

## Context

Claude Code runs the status line command after each assistant message and on other triggers, so `cos statusline` starts many times an hour. It has to start fast, never fail the status line, and be easy to install. The same binary also sets up Claude Code's settings, checks the stack and prints reports.

Options considered: a shell script (fast, but sending OTLP and doing the budget maths in shell is fragile), Python (slow to start and needs a runtime), Node (also needs a runtime) and Go.

## Decision

- `cos` is written in Go, built as one static binary per platform.
- The standard library comes first. The OTLP sender is a small hand-written client for OTLP over HTTP, so the status line path pulls in no SDK. Each dependency needs a reason in the commit that adds it.
- The compose files, rules and dashboards are embedded in the binary, so a user needs only `cos` and Docker.

## Consequences

- No runtime to install, and start-up in milliseconds.
- A hand-written OTLP encoder has to be tested against a real collector, which the end-to-end tests do.
- Contributors need Go.
