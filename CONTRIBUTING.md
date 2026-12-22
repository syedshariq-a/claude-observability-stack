# Contributing

Claude Observability Stack is in early development. Please open an issue before starting on anything large.

## Setting up

You need Go 1.27, just, golangci-lint 2, pre-commit and Docker.

```bash
just setup       # Go modules and the git hooks
just lint test   # what CI runs first
```

## Conventions

- **Tests first.** A feature is done when an automated test proves it, not when it was tried by hand.
- **Standard library first.** Each new dependency needs a reason in the commit that adds it.
- **Nothing between Claude Code and Anthropic.** Data comes only from Claude Code's OpenTelemetry export and its status line. See [ADR 0001](docs/adr/0001-no-proxy.md).
- **Alert and recording rules have unit tests** run by `promtool test rules`.
- **Dashboards are generated from Go code.** Never edit the JSON in `deploy/dashboards/` by hand.
- **Fixtures carry no personal data**: no email addresses, account or organization IDs, session IDs, file paths or prompts. A test enforces it.
- **Docs ship with the feature**, in the same commit.
- **Decisions are recorded.** If a choice would surprise the next reader, add a short record in `docs/adr/`.

## Commits

- Use [Conventional Commits](https://www.conventionalcommits.org/) with the area as the scope: `feat(statusline): send plan gauges over OTLP`.
- Make each commit one complete change with its tests and docs, passing `just lint test`.
- Explain why in the body when the reason is not obvious.
- Update `CHANGELOG.md` in the same commit as any change a user would notice.
