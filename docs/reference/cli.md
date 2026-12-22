# The cos command

`cos` is one binary. Run `cos <command> -h` for a command's flags.

| Command | Does |
| --- | --- |
| [`cos setup`](#cos-setup) | Points Claude Code's telemetry at the stack and makes `cos` its status line |
| [`cos statusline`](statusline.md) | The status line command Claude Code runs |
| `cos demo` | Sends demonstration telemetry to the stack |
| `cos version` | Prints the version |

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
