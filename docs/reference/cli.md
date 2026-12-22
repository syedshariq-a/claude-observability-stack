# The cos command

`cos` is one binary. Run `cos <command> -h` for a command's flags.

| Command | Does |
| --- | --- |
| [`cos stack`](#cos-stack) | Starts, stops or shows the stack in Docker |
| [`cos setup`](#cos-setup) | Points Claude Code's telemetry at the stack and makes `cos` its status line |
| [`cos doctor`](#cos-doctor) | Checks the setup, the stack and the data, and says how to fix problems |
| [`cos statusline`](statusline.md) | The status line command Claude Code runs |
| `cos demo` | Sends demonstration telemetry to the stack |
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
| `OTEL_EXPORTER_OTLP_METRICS_TEMPORALITY_PREFERENCE` | `delta`, Claude Code's default, set so a change of default cannot break the totals ([ADR 0003](../adr/0003-keep-delta-temporality.md)) |

It sets `statusLine` to run `cos statusline`. If you already have a status line, `cos` runs your command too and shows its output after its own (`--wrap`), and keeps the setting's other fields such as `padding`. Running `cos setup` again changes nothing.

Prompt text stays redacted. `--log-prompts` also sets `OTEL_LOG_USER_PROMPTS=1`, which stores every prompt you write in Loki on your machine.

Settings in other files, such as a project's `.claude/settings.json` or managed settings, can override the user settings. `cos doctor` reports what the running environment ends up with.

## cos doctor

Checks each piece between Claude Code and the dashboards, in the order data flows, and prints one line per check with a fix for each problem. It exits with 1 if a check failed.

| Check | Fails or warns when |
| --- | --- |
| Telemetry settings | Telemetry is off, the exporters lack `otlp`, the endpoint or protocol is not the stack's, or temporality is not delta. It reads the settings file's `env` and the environment it runs in. |
| Status line setting | The status line does not run `cos statusline`. |
| Status line runs | The status line has not run yet, or its log shows a problem, such as a collector that was down. |
| Docker | Docker does not answer. |
| Docker credential helper | The `credsStore` helper in Docker's `config.json` does not answer within 5 seconds. Docker Desktop's helper does this when Docker Desktop is not running, and every image pull then hangs. |
| Collector, Prometheus, Loki, Alertmanager, Grafana | The service is not ready. Loki reports not ready for about 15 seconds after it starts. |
| Claude Code telemetry | Prometheus has no Claude Code metrics from the last 24 hours. |
| Plan readings | Prometheus has no plan reading from the last 5 minutes. |
| Clock | Prometheus's clock is more than 30 seconds (warning) or 2 minutes (failure) away from this machine's. A Docker VM's clock can drift, and plan alerts ignore readings more than 5 minutes old. |
