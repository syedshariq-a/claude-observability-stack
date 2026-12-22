# The stack

Five containers, defined in [`deploy/compose/compose.yaml`](../../deploy/compose/compose.yaml). `cos stack up` writes these files, which the binary carries, to `~/.local/share/claude-observability-stack` and starts them; from a clone of this repository, `just stack-up` does the same from `deploy/`. Each one's configuration is copied into a small image at build time instead of being mounted, so the stack also runs where Docker lives in a virtual machine that cannot see your folders (Colima, for example).

| Service | Image | Port on 127.0.0.1 | Role |
| --- | --- | --- | --- |
| `collector` | `otel/opentelemetry-collector-contrib:0.167.0` | 4317 (gRPC), 4318 (HTTP), 13133 (health) | Receives OTLP from Claude Code and `cos`, drops identity attributes, forwards metrics and events |
| `prometheus` | `prom/prometheus:v3.17.0` | 9090 | Stores metrics through its OTLP receiver, evaluates recording and alert rules |
| `loki` | `grafana/loki:3.7.11` | 3100 | Stores Claude Code's events |
| `alertmanager` | `prom/alertmanager:v0.35.1` | 9093 | Holds firing alerts. No receiver by default |
| `grafana` | `grafana/grafana:13.4.0` | 3000 | The [dashboards](dashboards.md), with the three data sources provisioned |

Every published port binds to 127.0.0.1 only, and a test fails if one does not. Inside the compose network the services listen on all interfaces, so they can reach each other.

## Data flow

```
Claude Code ──OTLP──▶ collector ──OTLP──▶ Prometheus ──▶ Grafana
cos statusline ─OTLP─▶    │                    │
                          └──OTLP──▶ Loki ─────┘──▶ Grafana
                                     Prometheus rules ──▶ Alertmanager
```

- **Metrics** go to Prometheus's OTLP receiver with native delta ingestion ([ADR 0003](../adr/0003-keep-delta-temporality.md), [ADR 0005](../adr/0005-prometheus-otlp-receiver.md)). Count totals with `sum_over_time`, never `rate()` or `increase()`.
- **Events** go to Loki's OTLP endpoint. `service.name` becomes the index label `service_name`. Event attributes such as `event_name`, `session_id`, `model` and `tool_name` become structured metadata, so filter on them after the stream selector: `{service_name=~"claude-code|claude-code-desktop"} | event_name="api_request"`. Sessions in the Claude desktop app report `claude-code-desktop`.
- **Identity attributes** (`user.*`, `organization.*`) are removed by the collector before either store sees them ([ADR 0004](../adr/0004-attributes-dropped.md)).

## Retention

Prometheus and Loki keep 400 days, so monthly and yearly panels have their data. Prometheus accepts samples up to 2 hours late.

The data lives in Docker volumes, not in the files' directory, so `cos stack down` and a new `cos stack up` keep it. An upgraded `cos` replaces the files with its own on `cos stack up`.

To delete the data, stop the stack and remove its volumes:

```bash
docker compose -f ~/.local/share/claude-observability-stack/compose/compose.yaml down --volumes
```

## Grafana login

Grafana requires a login: anonymous access and sign-up are off. The `admin` password is generated at first start and kept in Grafana's volume. Print it with:

```bash
cos stack password
```

## Recording raw telemetry

The `capture` profile replaces the collector with one that writes everything it receives to files, unchanged. It was used to record the [fixtures](telemetry.md). It holds your account's identity attributes, so keep its output private.

```bash
docker compose -f deploy/compose/compose.yaml stop collector
docker compose -f deploy/compose/compose.yaml --profile capture up -d capture
```
