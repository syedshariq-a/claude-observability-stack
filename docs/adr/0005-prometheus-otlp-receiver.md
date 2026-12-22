# 0005: Metrics reach Prometheus through its OTLP receiver

Status: accepted, 2026-12-22

## Context

The collector can hand metrics to Prometheus in three ways: expose them for Prometheus to scrape (the collector's `prometheus` exporter), push them with Prometheus remote write, or push them as OTLP to the receiver built into Prometheus 3.

[ADR 0003](0003-keep-delta-temporality.md) keeps Claude Code's delta sums as they are. Only the OTLP receiver can store deltas natively (`otlp-native-delta-ingestion`). The scrape exporter and remote write both need cumulative series, which brings back the problems ADR 0003 avoids.

## Decision

- The collector exports metrics with its `otlp_http` exporter to `http://prometheus:9090/api/v1/otlp`.
- Prometheus runs with `--web.enable-otlp-receiver` and scrapes nothing.
- Metric and label names use Prometheus's default translation (`UnderscoreEscapingWithSuffixes`), so names look like ordinary Prometheus names: `claude_code_token_usage_tokens_total`.

## Consequences

- One protocol from Claude Code to storage, with no translation step in the collector.
- Prometheus's OTLP receiver is newer than remote write and its options still change between releases. The configuration is checked with `promtool` in CI, and the end-to-end test reads back the stored names.
- An existing Prometheus can take the same data only if it is version 3 with the same two flags. [Using an existing Grafana or Prometheus](../guides/existing-prometheus.md) covers that.
