# 0001: No proxy: data comes from Claude Code's OpenTelemetry export and its status line

Status: accepted, 2026-12-22

## Context

There are two ways to see what Claude Code does with a plan.

- **Sit in the request path.** A local proxy between Claude Code and Anthropic's API would see every request and response, including the rate-limit headers. It would also have to carry the user's sign-in token for their Pro, Max or Ultra plan. Anthropic's terms do not allow plan credentials to be routed through or used by third-party software in that way, and a proxy that holds them is a target in its own right.
- **Read what Claude Code already publishes.** Claude Code has a built-in [OpenTelemetry export](https://code.claude.com/docs/en/monitoring-usage) of metrics (tokens, cost, sessions, active time, edits) and events (prompts by length only, API requests, errors, tool results). Its [status line](https://code.claude.com/docs/en/statusline) receives JSON on standard input that includes `rate_limits.five_hour` and `rate_limits.seven_day`, each with `used_percentage` and `resets_at`, for plan subscribers.

## Decision

- Nothing sits between Claude Code and Anthropic. The project never reads, stores or forwards the user's credentials.
- Usage, latency and tool data come from Claude Code's OpenTelemetry export into a local OpenTelemetry Collector.
- Plan usage comes from the status line: `cos statusline` is run by Claude Code as its status line command, reads the JSON, keeps only the `rate_limits` fields and sends them to the same collector as gauges.

## Consequences

- No request or response bodies, and no rate-limit headers. The project sees what Claude Code chooses to export, at the detail it chooses.
- Plan usage updates only while an interactive Claude Code session is open and redrawing its status line. Usage from claude.ai or the desktop app counts against the same limits but appears only at the next refresh.
- If Claude Code drops a field, the project loses that data and cannot work around it. Recorded fixtures (with the Claude Code version) make such a change visible in tests.
