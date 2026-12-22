# `cos statusline`

Claude Code runs its status line command at the start of a session and after each assistant message, with a JSON description of the session on standard input ([details](telemetry.md#5-the-status-line)). Used as that command, `cos statusline` does three things:

1. Prints one line: the model, each plan window's use and time to reset, a projected exhaustion when the recent pace would use up the window before it resets, and a marker when a plan alert is firing.
2. Sends the plan usage to the collector as three gauges per window.
3. Exits 0, whatever happens. A stopped collector, broken JSON, a missing field or a timeout never break the status line.

```text
⚠ PlanBudgetFastBurn | Opus 5.6 | 5h 50% (out in 1h15m, resets in 2h00m) | 7d 61% (resets in 3d4h)
```

Before the first response of a session, and for API key users, Claude Code sends no plan usage, so the line says `no plan data yet` and nothing is sent.

## What it reads, and what it sends

It reads only `model.display_name` (or `model.id`) and `rate_limits.five_hour` and `rate_limits.seven_day`. Session IDs, paths, costs and the rest of the input are never read, and a test checks that the request it sends holds nothing else.

It sends, for each window (`window="5h"` or `window="7d"`):

| Sent as | Stored in Prometheus as | Value |
| --- | --- | --- |
| `cos.plan.used` (unit `1`) | `cos_plan_used_ratio` | Fraction of the window used, 0 to 1 |
| `cos.plan.resets_at` (unit `s`) | `cos_plan_resets_at_seconds` | When the window resets, Unix seconds |
| `cos.plan.observed_timestamp` (unit `s`) | `cos_plan_observed_timestamp_seconds` | When this reading was taken, Unix seconds |

The only resource attribute is `service.name="claude-observability-stack"`, so Prometheus gives these `job="claude-observability-stack"` and no `instance`. Each run is a new process; with no per-process identity, every run adds a sample to the same series. The end-to-end test runs the binary 20 times and checks that Prometheus holds exactly one series per window.

## Several sessions at once

The plan windows belong to the account, so every open Claude Code session reports the same numbers, and an idle session can redraw with an older, lower one. `cos` keeps a small state file shared by all sessions and merges each reading into it:

- a later reset time starts a new window;
- an earlier reset time is a stale reading and is ignored;
- for the same reset time (within a minute), use never goes down.

What is sent and shown is the merged value. The state file is replaced atomically, so concurrent runs never leave it half written.

## Timing

- Network calls share one deadline, 150 ms by default: the send to the collector and the query to Alertmanager run at the same time.
- A send happens at most every 15 seconds, unless a value changed. Only a send that succeeded counts, because Claude Code cancels a run still going when the next one starts.
- [Performance](performance.md) has measured run times.

## Wrapping an existing status line

`--wrap '<command>'` runs your existing status line command with the same input and shows its output first. Its own failures are logged and do not hide the plan usage.

```json
{
  "statusLine": {
    "type": "command",
    "command": "cos statusline --wrap '~/.claude/statusline.sh'"
  }
}
```

## Settings

| Variable | Default | Meaning |
| --- | --- | --- |
| `COS_OTLP_ENDPOINT` | `http://127.0.0.1:4318` | The collector's OTLP/HTTP address |
| `COS_ALERTMANAGER_URL` | `http://127.0.0.1:9093` | Where to look for firing plan alerts |
| `COS_TIMEOUT` | `150ms` | Shared deadline for the network calls |
| `COS_SEND_INTERVAL` | `15s` | Least time between sends of unchanged values. `0` sends every run |
| `COS_CACHE_DIR` | `$XDG_CACHE_HOME/claude-observability-stack`, or `~/.cache/claude-observability-stack` | Holds `state.json` and `statusline.log` |

Problems are written to `statusline.log` in the cache directory, which is emptied when it passes 64 KB.

## Limits

- Plan usage updates only while an interactive Claude Code session redraws its status line. It does not run in `claude -p`, and usage from claude.ai or the desktop app shows up only at the next redraw.
- Claude Code reports whole percents, so a projection needs some history: the line shows one only when the last 15 minutes (4 hours for the weekly window) show a rise. The state file keeps 4 hours of readings per window, only the first and last of each run of equal readings, so it stays small however often the line redraws.
