# 0003: Keep Claude Code's delta sums, and store them in Prometheus as they are

Status: accepted, 2026-12-22

## Context

Claude Code exports its counters (tokens, cost, sessions, active time, lines, commits) as **delta** sums, and it can be switched to cumulative ([telemetry](../reference/telemetry.md#3-temporality)). Its resource has no `service.instance.id`: processes are told apart only by `session.id` on each data point. A `claude -p` run exports once, at exit.

Prometheus works best with cumulative counters, and computes `increase()` from the difference between samples. Three ways to bridge that were considered:

1. **Ask Claude Code for cumulative sums.** Each session is then its own series. A series' first sample already includes all usage up to it, and `increase()` cannot see that. A `claude -p` run has only one sample, so it would count as zero.
2. **Convert in the collector** with the `delta_to_cumulative` processor. Each stream is still per session, so it has the same first-sample problem, and it adds state that is lost whenever the collector restarts. Merging streams across sessions to avoid that would lose data whenever two sessions report at once.
3. **Store the deltas as they are.** Prometheus 3 has an OTLP receiver, and its `otlp-native-delta-ingestion` feature stores each delta as a sample. Totals are `sum_over_time()` over a range, so every export counts, including the first and only one.

Option 3 was tested before choosing it: recorded exports were replayed through the collector into Prometheus 3.17, and the totals matched exactly for a single-export `claude -p` run, an interactive session, two sessions with identical labels and timestamps, the same export sent twice, and a restart of the collector and Prometheus between exports.

## Decision

- Claude Code keeps its default delta temporality. `cos setup` sets `OTEL_EXPORTER_OTLP_METRICS_TEMPORALITY_PREFERENCE=delta` explicitly, so a change of default cannot silently break the queries.
- The collector forwards metrics unchanged (apart from [ADR 0004](0004-attributes-dropped.md)) to Prometheus's OTLP receiver at `/api/v1/otlp`, which is started with `--web.enable-otlp-receiver` and `--enable-feature=otlp-native-delta-ingestion`.
- `session.id` stays on metrics: it is what keeps two concurrent sessions' deltas apart. Every query aggregates it away.
- Every usage query is a sum of samples: `sum_over_time(metric[range])`, never `rate()` or `increase()`.
- `storage.tsdb.out_of_order_time_window` is 2 hours, so late exports are still stored.

## Consequences

- `otlp-native-delta-ingestion` is an experimental Prometheus feature. If it changes, the end-to-end tests fail and this decision is revisited. The fallback is option 2 with a long `max_stale`.
- Standard Grafana counter panels and `rate()` give wrong answers on these series. The dashboards here are generated, so they use `sum_over_time` consistently. Anyone writing their own queries needs to know, which the docs say.
- One series per session and attribute set. A heavy user might start a few hundred sessions a week; with about twenty series each, that is a few thousand series a week. This is small for a local Prometheus.
- This choice also settles how metrics reach Prometheus: the OTLP receiver, not remote write, because only the OTLP receiver has native delta ingestion.
