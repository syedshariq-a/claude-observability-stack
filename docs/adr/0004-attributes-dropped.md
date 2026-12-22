# 0004: The collector drops the account's identity before anything is stored

Status: accepted, 2026-12-22

## Context

Claude Code puts `user.email`, `user.id`, `user.account_uuid`, `user.account_id` and `organization.id` on every metric data point and every event ([telemetry](../reference/telemetry.md#4-resource-attributes-job-and-instance)). They sit on the data points and log records, not on the resource, so a processor that edits only resource attributes would remove nothing.

On one person's machine these say nothing useful: every series would carry the same values. They would, however, end up in Prometheus and Loki, in dashboards, in screenshots and in anything exported from them.

Claude Code can leave out some of them itself (`OTEL_METRICS_INCLUDE_ACCOUNT_UUID=false`), but not `user.email` or `organization.id`, and a user may already have telemetry settings of their own.

Prompt and response text are a separate case: Claude Code sends them only when the user turns on `OTEL_LOG_USER_PROMPTS` or `OTEL_LOG_ASSISTANT_RESPONSES`. Otherwise the attributes hold `<REDACTED>`.

## Decision

- The collector's `transform/scrub` processor deletes every attribute whose name starts with `user.` or `organization.` from metric data points and log records, before any exporter. Matching by prefix also catches identity attributes added later under those names.
- `session.id` is kept on metrics and events. [ADR 0003](0003-keep-delta-temporality.md) needs it on metrics, and on events it is what links a prompt to its requests and tool calls. It is a random ID that means nothing outside this machine.
- In Loki, event attributes are stored as structured metadata, not index labels, so `session.id` creates no streams.
- Prompt logging stays off by default. `cos setup` turns it on only with `--log-prompts`, and says what that stores.
- Recorded fixtures go further: they are scrubbed by allowlist, with placeholders for session and prompt IDs, and a test fails on any email address, UUID, file path or identity attribute in `testdata/`.

## Consequences

- A team that wants per-user dashboards later needs a different collector configuration. That is out of scope for a local stack.
- If Claude Code renames these attributes outside the `user.` and `organization.` prefixes, they would be stored until the collector is updated. The end-to-end test checks the labels actually stored in Prometheus and Loki, so a fixture recorded from a new Claude Code version would show it.
