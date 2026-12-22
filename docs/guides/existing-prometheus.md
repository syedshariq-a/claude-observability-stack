# Using an existing Grafana or Prometheus

The stack is the easy path. If you already run Prometheus, Loki or Grafana, you can send Claude Code's data to them instead and use the rules and dashboards from this repository. Every file below is in [`deploy/`](../../deploy), and `cos stack up` writes the same files to `~/.local/share/claude-observability-stack`.

## Prometheus

Prometheus must be version 3, with its OTLP receiver on and delta sums stored as they are ([ADR 0003](../adr/0003-keep-delta-temporality.md), [ADR 0005](../adr/0005-prometheus-otlp-receiver.md)):

```bash
prometheus --web.enable-otlp-receiver --enable-feature=otlp-native-delta-ingestion ...
```

In `prometheus.yml`, keep metric names as the rules and dashboards expect, and accept late samples:

```yaml
otlp:
  translation_strategy: UnderscoreEscapingWithSuffixes
storage:
  tsdb:
    out_of_order_time_window: 2h
```

Load the recording and alert rules from [`deploy/rules/plan-budget.yml`](../../deploy/rules/plan-budget.yml), with a 15-second evaluation interval or shorter. The alerts need it: a reading counts for 5 minutes and the alerts fire after 2.

Do not convert the sums to cumulative on the way in. Totals are `sum_over_time` over the stored deltas; `rate()` and `increase()` give wrong answers on them.

## Collector

Claude Code and `cos statusline` send OTLP to one endpoint. If you have your own collector, give it an OTLP receiver and send metrics to `http://<prometheus>/api/v1/otlp` and logs to `http://<loki>/otlp`. Keep the `transform/scrub` processor from [`deploy/compose/collector/config.yaml`](../../deploy/compose/collector/config.yaml): it removes the `user.*` and `organization.*` attributes Claude Code puts on every point ([ADR 0004](../adr/0004-attributes-dropped.md)).

Then point Claude Code at your collector. This also sets `COS_OTLP_ENDPOINT`, so the status line's plan readings go there too:

```bash
cos setup --endpoint http://<collector>:4318
```

## Loki

Loki 3 takes OTLP at `/otlp`. Leave `allow_structured_metadata` on (the default), so event attributes such as `event.name` and `session.id` stay structured metadata instead of becoming stream labels.

## Grafana

The dashboards are in [`deploy/dashboards`](../../deploy/dashboards), in Grafana's classic JSON model, so Grafana 10 and later can load them. They refer to their data sources by UID: `prometheus` and `loki`. Either give your data sources those UIDs, or replace the UIDs in the JSON before you import it.

The plan alerts panel queries Prometheus's `ALERTS` series, so it needs the rules loaded in the Prometheus the `prometheus` data source points to.

## Alertmanager

The plan alerts carry `component="plan-budget"`. Copy the two `inhibit_rules` from [`deploy/compose/alertmanager/alertmanager.yml`](../../deploy/compose/alertmanager/alertmanager.yml), so a fast burn hides the slow burn alert and 95 % hides 80 %. [Alert webhooks](alert-webhooks.md) shows how to send the alerts on.

## The status line

`cos statusline` asks Alertmanager which plan alerts are firing. Point it at yours with `COS_ALERTMANAGER_URL` in the `env` block of `~/.claude/settings.json`; see the [status line reference](../reference/statusline.md).
