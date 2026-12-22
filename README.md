# Claude Observability Stack

SLOs for your Claude Code plan: Claude Code's own OpenTelemetry export in a local Prometheus, Loki and Grafana stack, with the 5-hour and weekly plan limits treated as error budgets.

> **Status: early development.** The repository, tooling and first decisions are in place. Nothing is ready to install yet.

Not affiliated with or endorsed by Anthropic. "Claude" and "Claude Code" are Anthropic's names for the product this project observes.

## What it will do

- Collect Claude Code's built-in metrics and events (tokens, requests, latency, tool calls, sessions) in a standard OpenTelemetry Collector, Prometheus, Loki, Grafana and Alertmanager stack on your machine.
- Turn the plan usage that Claude Code shows its status line into metrics, with a small Go binary, `cos`.
- Treat each plan window as an error budget: burn rate, projected time to exhaustion, and multi-window burn-rate alerts with unit tests.
- Keep everything local. Nothing sits between Claude Code and Anthropic, and nothing leaves your machine.

Read the [decisions](docs/adr/index.md) behind it.

## Working on it

You need [Go](https://go.dev/) 1.27, [just](https://just.systems/), [golangci-lint](https://golangci-lint.run/) 2, [pre-commit](https://pre-commit.com/) and Docker.

```bash
just setup
just lint test
```

[CONTRIBUTING](CONTRIBUTING.md) has the conventions.

## License

[Apache 2.0](LICENSE)
