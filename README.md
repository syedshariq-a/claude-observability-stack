# Claude Observability Stack

SLOs for your Claude Code plan: Claude Code's own OpenTelemetry export in a local Prometheus, Loki and Grafana stack, with the 5-hour and weekly plan limits treated as error budgets.

![The plan budget dashboard: use, time to reset, burn ratios and projected run-out for the 5-hour and weekly windows, with a slow-burn alert firing](docs/images/plan-budget.png)

Not affiliated with or endorsed by Anthropic. "Claude" and "Claude Code" are Anthropic's names for the product this project observes.

## What you get

- **Plan budgets.** Your 5-hour and weekly windows as error budgets: how fast you are using them compared with the pace that lasts until the reset, when they run out at that pace, and multi-window burn-rate alerts with unit tests.
- **Dashboards.** [Four Grafana dashboards](docs/reference/dashboards.md), written as Go code: plan budget, usage (tokens, cache hits, estimated cost, latency), sessions and tools, and value (lines, commits, cost per commit).
- **A status line.** `cos statusline` shows your plan use and sends it to the stack, and puts a firing plan alert in front of you.
- **A report.** `cos report` sums up today and this week in the terminal or as JSON.
- **Standard parts.** OpenTelemetry Collector, Prometheus, Loki, Grafana and Alertmanager in Docker, on 127.0.0.1 only. Nothing sits between Claude Code and Anthropic, and nothing leaves your machine.

## Quick start

You need Docker with Compose, and Claude Code. The plan budgets need a Pro, Max or Ultra plan; everything else works with any account.

```bash
go install github.com/syedshariq-a/claude-observability-stack/cmd/cos@latest
cos stack up
cos setup
cos setup --apply
cos doctor
```

1. Installs `cos` (Go 1.27 or later).
2. Starts the stack. The first start builds its images and takes a few minutes.
3. Shows the change it would make to `~/.claude/settings.json`: telemetry on, sent to the stack, and `cos` as your status line. An existing status line keeps running, after `cos`'s part.
4. Makes that change, after backing the file up.
5. Checks every piece and says how to fix what is wrong.

Start a new Claude Code session, then open Grafana at <http://127.0.0.1:3000>. Sign in as `admin` with the password from `cos stack password`. CI runs these steps, installing from the checkout, on a fresh machine for every push.

No Claude Code at hand? `cos demo --live` fills the dashboards with made-up data.

## How the error budget works

Each plan window is a budget that refills at its reset. The status line reports how much is used, `u`, and when the window resets, `R`. At any moment, the pace that uses exactly the rest by the reset is

```
sustainable rate = (1 − u) / (R − now)
```

The **burn ratio** is how fast you have actually used the window over a recent stretch, divided by that sustainable rate. At 1 you run out exactly at the reset; at 2, halfway there. As in Google's SRE practice, an alert needs a high burn ratio over a long and a short lookback at once, so it fires quickly on a sprint and stops soon after you slow down:

| Alert | Fires when |
| --- | --- |
| `PlanBudgetFastBurn` | 5-hour burn above 3 over 15 minutes and 5 minutes |
| `PlanBudgetSlowBurn` | 5-hour burn above 1.5 over 1 hour and 15 minutes |
| `PlanBudgetWeeklyBurn` | weekly burn above 1.5 over 24 hours and 4 hours |
| `PlanBudgetUsed80`, `PlanBudgetUsed95` | a window is 80 % or 95 % used |

[Your plan limit is an error budget](docs/concepts/plan-error-budget.md) explains it with a worked example, and [ADR 0006](docs/adr/0006-plan-error-budget.md) explains the choices. The rules are tested with `promtool`, against expected values from the same Go code the status line uses.

## Privacy

- **Local only.** Everything runs on your machine, every port binds to 127.0.0.1, and Grafana needs a login. `cos` never touches your Claude login and never sits in the path to Anthropic ([ADR 0001](docs/adr/0001-no-proxy.md)).
- **What is kept.** Claude Code's metrics and events: token counts, estimated cost, durations, tool names and outcomes, lines changed, session IDs. The status line sends only each window's use and reset time.
- **What is not.** Prompt text, Claude's responses, and tool details such as Bash commands and file paths: Claude Code redacts all three by default, and `cos setup` keeps it that way. `cos setup --log-prompts` records prompt text only. Your account's email, account and organization IDs are removed by the collector before anything is stored ([ADR 0004](docs/adr/0004-attributes-dropped.md)). `cos doctor` says what your settings let through.
- **How long.** 400 days, in Docker volumes. `cos stack down` keeps them; [the stack reference](docs/reference/stack.md) shows how to delete them.

## Documentation

- [Commands](docs/reference/cli.md): `stack`, `setup`, `doctor`, `report`, `statusline`, `demo`
- [The stack](docs/reference/stack.md), [dashboards](docs/reference/dashboards.md), [status line](docs/reference/statusline.md), [Claude Code's telemetry as stored](docs/reference/telemetry.md), [status line run time](docs/reference/performance.md)
- Guides: [alert webhooks](docs/guides/alert-webhooks.md), [an existing Prometheus or Grafana](docs/guides/existing-prometheus.md), [adding Langfuse for conversation traces](docs/guides/langfuse.md)
- [Decisions](docs/adr/index.md)

## Prior art

Checked 2026-12-22. Other tools cover parts of this, and some forecast when you will hit a plan limit:

| Project | What it does | How this one differs |
| --- | --- | --- |
| [ccusage](https://github.com/ccusage/ccusage) | Reports daily usage, cost and 5-hour blocks from Claude Code's local transcript files | Reports after the fact; no metrics store, alerts or dashboards |
| [claude-code-monitoring-guide](https://github.com/anthropics/claude-code-monitoring-guide) | Anthropic's guide: a Collector, Prometheus and Grafana compose file, and a write-up on measuring return on investment | A starting point, last changed in July 2025: no plan limits or alert rules |
| [claude-statusline-burnrate](https://github.com/Gui-Gou/claude-statusline-burnrate) and menu-bar apps | Show plan use in the status line or menu bar, some with a forecast | No history, dashboards or tested alert rules |
| [Langfuse's Claude Code integration](https://langfuse.com/integrations/developer-tools/claude-code) | Sends each conversation turn to Langfuse as a trace | Conversation content rather than usage metrics; it [works alongside this stack](docs/guides/langfuse.md) |

## Working on it

You need [Go](https://go.dev/) 1.27, [just](https://just.systems/), [golangci-lint](https://golangci-lint.run/) 2, [pre-commit](https://pre-commit.com/) and Docker.

```bash
just setup
just lint test
just stack-up e2e
```

[CONTRIBUTING](CONTRIBUTING.md) has the conventions.

## License

[Apache 2.0](LICENSE)
