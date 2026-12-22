# The cos command

`cos` is one binary. Run `cos <command> -h` for a command's flags.

| Command | Does |
| --- | --- |
| [`cos stack`](#cos-stack) | Starts, stops or shows the stack in Docker |
| [`cos setup`](#cos-setup) | Points Claude Code's telemetry at the stack and makes `cos` its status line |
| [`cos doctor`](#cos-doctor) | Checks the setup, the stack and the data, and says how to fix problems |
| [`cos report`](#cos-report) | Summarizes today's and this week's usage and the plan windows |
| [`cos statusline`](statusline.md) | The status line command Claude Code runs |
| [`cos demo`](#cos-demo) | Sends made-up telemetry to the stack, so the dashboards have something to show |
| `cos version` | Prints the version |

## cos stack

Runs the [stack](stack.md) with Docker Compose. Only Docker is needed: the stack's compose files, rules and dashboards are inside the `cos` binary.

| Command | Does |
| --- | --- |
| `cos stack up` | Writes the stack's files to `~/.local/share/claude-observability-stack` (or `$XDG_DATA_HOME/claude-observability-stack`, or `--dir`) and starts the stack, building its images. It returns once every service is ready. The first start takes a few minutes. |
| `cos stack down` | Stops the stack. The data stays in Docker volumes. |
| `cos stack status` | Shows the containers. |
| `cos stack password` | Prints Grafana's `admin` password, generated at first start. |

`cos stack up` replaces its own folders in that directory each time, so an upgraded `cos` brings its own configuration. It refuses to write into a directory that is not empty and was not made by `cos`.

## cos setup

Changes Claude Code's user settings file, `~/.claude/settings.json` (or `$CLAUDE_CONFIG_DIR/settings.json`), so that new sessions send their telemetry to the stack and run `cos statusline`.

By default it only shows the change, as a diff. Nothing is written until you run it again with `--apply`, which first copies the old file to `settings.json.cos-backup-<date>-<time>`. To undo, copy the backup back.

It sets these variables in the file's `env` block, and changes nothing else in it:

| Variable | Value |
| --- | --- |
| `CLAUDE_CODE_ENABLE_TELEMETRY` | `1` |
| `OTEL_METRICS_EXPORTER`, `OTEL_LOGS_EXPORTER` | `otlp`, added to any exporters already listed |
| `OTEL_EXPORTER_OTLP_PROTOCOL` | `http/protobuf` |
| `OTEL_EXPORTER_OTLP_ENDPOINT` | `http://127.0.0.1:4318`, or `--endpoint` |
| `COS_OTLP_ENDPOINT` | The same, only when `--endpoint` is not the default, for `cos statusline` |
| `OTEL_EXPORTER_OTLP_METRICS_TEMPORALITY_PREFERENCE` | `delta`, Claude Code's default, set so a change of default cannot break the totals ([ADR 0003](../adr/0003-keep-delta-temporality.md)) |

It sets `statusLine` to run `cos statusline`. If you already have a status line, `cos` runs your command too and shows its output after its own (`--wrap`), and keeps the setting's other fields such as `padding`. Running `cos setup` again changes nothing.

Prompt text, response text and tool details stay redacted, as Claude Code sends them by default. `--log-prompts` also sets `OTEL_LOG_USER_PROMPTS=1`, which stores every prompt you write in Loki on your machine. Response text follows that setting unless `OTEL_LOG_ASSISTANT_RESPONSES` is set, so `--log-prompts` sets it to `0` if you have not chosen.

It edits the user settings because Claude Code takes telemetry variables only from there, not from a project's `.claude/settings.json`. The Claude desktop app's Code sessions read the same file, so they send telemetry too, as `claude-code-desktop`. They have no status line, so plan readings come only from sessions in a terminal. Managed settings can still override them; `cos doctor` checks the user settings and the environment it runs in.

## cos doctor

Checks each piece between Claude Code and the dashboards, in the order data flows, and prints one line per check with a fix for each problem. It exits with 1 if a check failed.

| Check | Fails or warns when |
| --- | --- |
| Telemetry settings | Telemetry is off, the exporters lack `otlp`, the endpoint or protocol is not the stack's, or temporality is not delta. It reads the settings file's `env` and the environment it runs in, and names any prompt text, response text or tool details the settings let into events. |
| Status line setting | The status line does not run `cos statusline`. |
| Status line runs | The status line has not run yet, or its log shows a problem, such as a collector that was down. |
| Docker | Docker does not answer. |
| Docker credential helper | The `credsStore` helper in Docker's `config.json` does not answer within 5 seconds. Docker Desktop's helper does this when Docker Desktop is not running, and every image pull then hangs. |
| Collector, Prometheus, Loki, Alertmanager, Grafana | The service is not ready. Loki reports not ready for about 15 seconds after it starts. |
| Claude Code telemetry | Prometheus has no Claude Code metrics from the last 24 hours. |
| Plan readings | Prometheus has no plan reading from the last 5 minutes. |
| Clock | Prometheus's clock is more than 30 seconds (warning) or 2 minutes (failure) away from this machine's. A Docker VM's clock can drift, and plan alerts ignore readings more than 5 minutes old. |

## cos report

Summarizes what Prometheus holds, in the terminal or, with `--json`, for scripts:

```
Claude Code usage at Tue 22 Dec 2026 15:04

Today (since 00:00)
  Tokens              1.23M   input 1.5k, output 47.7k, cache read 1.10M, cache write 80.2k
  Cache hits          93%     of input tokens
  Cost                $12.34  at API prices
    claude-opus-5-5   1.23M   $11.90
    claude-haiku-5-5  2.4k    $0.44

This week (since Mon 21 Dec)
  ...

Plan
  5-hour  42% used  resets in 2h10m  burn 3.60 short, 1.25 long, runs out in 36m (15:40)
  Weekly  20% used  resets in 4d3h   burn 0.90 short, runs out in 1d11h (Thu 02:04)
  Firing: PlanBudgetFastBurn (5h)
```

- **Today** starts at midnight and **this week** on Monday at midnight, in your time zone.
- **Cache hits** is the share of input tokens read from the cache: cache reads over input, cache reads and cache writes together.
- **Cost** is Claude Code's estimate of what the tokens would cost at API prices. On a plan you do not pay it; it shows what the plan is worth.
- **Plan** comes from the same recording rules as the alerts and the plan dashboard ([concept](../concepts/plan-error-budget.md)): use, time to reset, the short and long burn ratios, and when the window runs out at the recent pace if that is before the reset. It lists the firing plan alerts, less those Alertmanager hides.

The output is checked by golden tests in `internal/report/testdata`.

## cos demo

Sends made-up Claude Code telemetry to the stack: four sessions over the last 1 hour 55 minutes, with prompts, API requests on three models, tool calls, edits, commits and the plan readings the status line would send. Metric names, labels and event fields match what Claude Code sends ([telemetry](telemetry.md)). The same `--seed` gives the same data, which is how the screenshots in this repository were made.

| Flag | Does |
| --- | --- |
| `--duration` | How far back the history starts. At most 1h55m, because Prometheus refuses samples more than 2 hours older than its newest. |
| `--live` | After the history, keeps sending as an active session would: a minute of activity each minute and a plan reading every 15 seconds, until Ctrl-C. Plan readings count for 5 minutes, so the plan panels and alerts need this to stay current. |
| `--seed` | Picks the made-up data. |
| `--replay` | Sends the recorded Claude Code sessions in `testdata/recorded` instead, moved to the present. |

The data looks real and stays for the retention period, so use a stack you keep for demonstrations, or [delete the volumes](stack.md#retention) afterwards. Costs use made-up prices.
