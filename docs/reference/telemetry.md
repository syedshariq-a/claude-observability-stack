# What Claude Code sends

Recorded on 2026-12-22 from Claude Code 2.1.354 on macOS (arm64), signed in with a Pro plan, into the `capture` profile of the compose file, which writes everything it receives to files. The scrubbed recordings are in [`testdata/recorded/`](../../testdata/recorded/), each with a `meta.json` that says how it was made. Claude Code changes often, so treat this as a dated observation, not a contract.

Runs recorded:

| Fixture | What ran |
| --- | --- |
| `print-default` | `claude -p --model haiku`, default telemetry settings |
| `print-cumulative` | The same, with `OTEL_EXPORTER_OTLP_METRICS_TEMPORALITY_PREFERENCE=cumulative` |
| `interactive` | One interactive session, three one-word prompts, `OTEL_METRIC_EXPORT_INTERVAL=10000` |
| `tools` | `claude -p` in a throwaway git repo: write a file, edit it, run a failing command, commit |
| `statusline` | The status line input of the interactive session (structure and `rate_limits` recorded, other values synthetic) |

All runs used a clean environment with only these telemetry variables set:

```bash
CLAUDE_CODE_ENABLE_TELEMETRY=1
OTEL_METRICS_EXPORTER=otlp
OTEL_LOGS_EXPORTER=otlp
OTEL_EXPORTER_OTLP_PROTOCOL=http/protobuf
OTEL_EXPORTER_OTLP_ENDPOINT=http://127.0.0.1:4318
```

## 1. Does export work on a plan login, and is cost sent?

Yes to both. Every data point carries `anthropic.plan` (here `pro`) and `anthropic.provider` (`firstParty`), and `claude_code.cost.usage` arrives in USD for plan users too. Claude Code computes it at list prices, so it is shown here only as **API-equivalent cost**, never as a bill.

A `claude -p` run that lasts three seconds still exports its metrics: Claude Code flushes them at exit, even with the default 60 s interval.

## 2. Names, units and attributes

As sent (OTLP), and as Prometheus 3.17 stores them with its OTLP receiver and the default `UnderscoreEscapingWithSuffixes` translation:

| OTLP metric | Unit | Prometheus name | Data point attributes seen |
| --- | --- | --- | --- |
| `claude_code.session.count` | | `claude_code_session_count_total` | `start_type` |
| `claude_code.token.usage` | `tokens` | `claude_code_token_usage_tokens_total` | `type` (`input`, `output`, `cacheRead`, `cacheCreation`), `model`, `query_source`, `effort` |
| `claude_code.cost.usage` | `USD` | `claude_code_cost_usage_USD_total` | `model`, `query_source`, `effort` |
| `claude_code.active_time.total` | `s` | `claude_code_active_time_seconds_total` | `type` (`user`, `cli`) |
| `claude_code.lines_of_code.count` | | `claude_code_lines_of_code_count_total` | `type` (`added`, `removed`), `model` |
| `claude_code.commit.count` | | `claude_code_commit_count_total` | |
| `claude_code.code_edit_tool.decision` | | `claude_code_code_edit_tool_decision_total` | `decision`, `tool_name`, `model`, `source`, `language` |

Note the capitals in `USD`. `claude_code.pull_request.count` was not produced in these runs.

Every data point also carries `session.id`, `terminal.type`, `anthropic.plan`, `anthropic.provider`, `anthropic.custom_base_url` (a boolean), and the identity attributes `user.email`, `user.id`, `user.account_uuid`, `user.account_id` and `organization.id`. Prometheus also showed `canonical_model`, which the documentation does not list.

Events arrive as OTLP log records with the event name in the body (`claude_code.api_request`) and in the `event.name` attribute (`api_request`). Seen: `user_prompt`, `api_request`, `assistant_response`, `tool_decision`, `tool_result`, `plugin_loaded`, `mcp_server_connection` and `managed_settings_resolved`. The useful attributes:

- `api_request`: `model`, `duration_ms`, `ttft_ms`, `input_tokens`, `output_tokens`, `cache_read_tokens`, `cache_creation_tokens`, `cost_usd`, `query_source`, `cache_outcome`, `request_id`.
- `tool_result`: `tool_name`, `success`, `duration_ms`, `error_type`, input and result sizes.
- `tool_decision`: `tool_name`, `decision`, `source`, `permission_mode`.
- `user_prompt`: `prompt_length`. The `prompt` and `prompt_text` attributes are present but hold `<REDACTED>`. `assistant_response` likewise has `response_length` and a redacted `response`.

Some numbers arrive as strings (`prompt_length`, `success`) and some as integers.

Requests with `query_source` `quota_check`, `generate_session_title` and `prompt_suggestion` appear as `api_request` events. In the metrics the same requests are grouped as `main` or `auxiliary`, so event and metric totals only agree when summed over every `query_source`.

## 3. Temporality

Claude Code exports **delta** sums by default (`aggregationTemporality: 1`): each export holds only what changed since the last, and only for the series that changed. With `OTEL_EXPORTER_OTLP_METRICS_TEMPORALITY_PREFERENCE=cumulative` it sends cumulative sums instead. [ADR 0003](../adr/0003-keep-delta-temporality.md) explains why this project keeps delta.

## 4. Resource attributes, `job` and `instance`

The resource carries only `service.name` (`claude-code`), `service.version`, `os.type`, `os.version` and `host.arch`. There is **no `service.instance.id`**, so Prometheus sets `job="claude-code"` and no `instance` label, and two Claude Code processes are told apart only by `session.id` on each data point. Sessions in the Claude desktop app report `service.name` `claude-code-desktop`, with the desktop app's version as `service.version` and `terminal.type` `non-interactive`, so metric queries never filter on `job` and event queries select both service names.

The identity attributes listed above are on every data point and log record, not on the resource. [ADR 0004](../adr/0004-attributes-dropped.md) says what the collector removes.

## 5. The status line

- It runs at session start, and again after each assistant message. In these runs it never ran on a timer: Claude Code has an optional `refreshInterval` setting for that, which was not set. Claude Code's documentation lists other triggers (compaction, permission mode changes, a rate limit window reaching its reset time) and a 300 ms debounce.
- It does not run at all in `claude -p`.
- The first run of a session, before any API response, has no `rate_limits` and nulls in `context_window`. `rate_limits` appeared from the first run after a response.
- The input carries far more than plan usage: `session_id`, `session_name`, `transcript_path`, `cwd`, `scratchpad_dir`, `workspace` paths, `cost`, `context_window` and `prompt_cache`. `cos statusline` reads only `rate_limits` and the model name, and sends nothing else.
- The command receives `COLUMNS` in its environment.

Recorded `rate_limits`, unchanged across four runs in 96 seconds:

```json
"rate_limits": {
  "five_hour": {"used_percentage": 43, "resets_at": 1797950400},
  "seven_day": {"used_percentage": 60, "resets_at": 1798102800}
}
```

## 6. Resolution and update gaps

- `used_percentage` arrived as a **whole number** in every run. JSON integers do not prove the value is always whole, but the design assumes it.
- `resets_at` was identical in every run of the session.
- Updates come only when the status line redraws. The recorded gaps (about 40 s) were set by the pacing of the test, so they are not evidence of real gaps. During agentic work an assistant message, and so a redraw, comes every few seconds. When the user is idle, nothing updates.

What this means for alerts: at the 5-hour window's sustainable pace (100 % in 5 h, 20 points an hour), a 2-minute lookback sees fewer than one point of change, so short lookbacks have to be longer than the usual SRE Workbook ratios suggest.

## Not covered

`api_retries_exhausted` and `pull_request.count` did not occur. `api_error` occurred only in a run that failed to sign in, whose capture was not kept. These are covered only by synthetic fixtures. Traces are out of scope. Usage from claude.ai or the desktop app counts against the same plan limits and shows up only in the next status line run.
