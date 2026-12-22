# Decisions

Each record covers one decision: the situation, what was chosen, and what it costs. Records are not rewritten when a decision changes. A new one replaces them. New records start from the [template](template.md).

| Record | Decision |
| --- | --- |
| [0001](0001-no-proxy.md) | No proxy: data comes from Claude Code's OpenTelemetry export and its status line |
| [0002](0002-go-for-the-binary.md) | Go for the `cos` binary |
| [0003](0003-keep-delta-temporality.md) | Keep Claude Code's delta sums, and store them in Prometheus as they are |
| [0004](0004-attributes-dropped.md) | The collector drops the account's identity before anything is stored |
| [0005](0005-prometheus-otlp-receiver.md) | Metrics reach Prometheus through its OTLP receiver |
| [0006](0006-plan-error-budget.md) | Plan limits as error budgets, with lookbacks long enough for whole percents |
