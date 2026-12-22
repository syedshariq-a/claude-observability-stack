# Dashboards

Grafana loads four dashboards into its **Claude Code** folder at start. They are written in Go with the [Grafana Foundation SDK](https://github.com/grafana/grafana-foundation-sdk) in `internal/dashboards`, and `just generate` writes them to `deploy/dashboards` as JSON. Change the Go code, not the JSON: CI fails if the two differ.

The screenshots show made-up data from `cos demo --live`.

Open Grafana at <http://127.0.0.1:3000> and sign in as `admin` with the password the stack generated at first start:

```bash
cos stack password
```

## Plan budget

The 5-hour and weekly plan windows as error budgets ([concept](../concepts/plan-error-budget.md)).

![Plan budget dashboard](../images/plan-budget.png)

| Panel | Shows |
| --- | --- |
| Used | Each window's use. Orange at 80 %, red at 95 %. |
| Resets in | Time until each window resets. |
| Burn, short | Burn ratio over 15 minutes (5-hour window) and 4 hours (weekly). |
| Burn, long | Burn ratio over 1 hour (5-hour window) and 24 hours (weekly). |
| Runs out | When the window runs out at the recent pace, if that is before the reset. |
| Use | Each window's use over time, from the status line readings. |
| Burn ratio | The four burn ratios over time, with a line at 1. |
| Firing plan alerts | The plan alerts firing now, as Alertmanager shows them. |

The panels under **Now** need a status line reading from the last five minutes, so they are empty while Claude Code is closed. The burn ratio history comes from Prometheus recording rules, which start when Prometheus starts and do not fill in the past.

## Usage

![Usage dashboard](../images/usage.png)

Tokens by type, estimated cost by model, the share of input read from the prompt cache, the number of API requests, API request duration (median and 95th percentile) and time to first token, from Claude Code's metrics and `api_request` events.

## Sessions and tools

![Sessions and tools dashboard](../images/sessions-and-tools.png)

Sessions, prompts, active time, tool calls by tool, the share of tool calls that succeeded, tool duration, and accepted or rejected file edits.

## Value

![Value dashboard](../images/value.png)

Lines of code added and removed, commits, and the estimated cost per commit, per line changed and per hour of active use.

## Estimated cost

Claude Code reports a cost for every request at API prices, also on a subscription, where nobody pays it. It shows what the same use would cost through the API. The dashboards call it estimated cost.

## Writing your own queries

Claude Code's counters are stored as deltas ([ADR 0003](../adr/0003-keep-delta-temporality.md)): each sample is what happened since the previous one. Sum them:

```promql
sum by (type) (sum_over_time(claude_code_token_usage_tokens_total[$__range]))
```

`rate()` and `increase()` give wrong answers on these series. A unit test checks that no generated dashboard uses them.

Events are in Loki, with their attributes as structured metadata:

```logql
sum by (tool_name) (count_over_time({service_name=~"claude-code|claude-code-desktop"} | event_name="tool_result" [$__range]))
```
