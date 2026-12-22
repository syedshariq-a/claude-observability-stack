package dashboards

import (
	"github.com/grafana/grafana-foundation-sdk/go/common"
	"github.com/grafana/grafana-foundation-sdk/go/dashboard"
	"github.com/grafana/grafana-foundation-sdk/go/prometheus"
)

// Claude Code's metrics, as Prometheus stores them (docs/reference/telemetry.md).
const (
	tokens        = "claude_code_token_usage_tokens_total"
	cost          = "claude_code_cost_usage_USD_total"
	activeTime    = "claude_code_active_time_seconds_total"
	sessions      = "claude_code_session_count_total"
	linesOfCode   = "claude_code_lines_of_code_count_total"
	commits       = "claude_code_commit_count_total"
	editDecisions = "claude_code_code_edit_tool_decision_total"
)

// FiringPlanAlerts lists the firing plan alerts, less those Alertmanager's
// inhibit rules hide (deploy/compose/alertmanager/alertmanager.yml).
const FiringPlanAlerts = `ALERTS{component="plan-budget", alertstate="firing"}
unless on (alertname, window) label_replace(ALERTS{alertname="PlanBudgetFastBurn", alertstate="firing"}, "alertname", "PlanBudgetSlowBurn", "", "")
unless on (alertname, window) label_replace(ALERTS{alertname="PlanBudgetUsed95", alertstate="firing"}, "alertname", "PlanBudgetUsed80", "", "")`

func planBudget() *dashboard.DashboardBuilder {
	return base("cos-plan-budget", "Plan budget",
		"Claude Code's 5-hour and weekly plan windows as error budgets: use, burn ratio and when the window runs out.").
		WithRow(dashboard.NewRowBuilder("Now")).
		WithPanel(statPanel("Used", "How much of each window is used.", "percentunit", 4).
			WithTarget(promNow("cos:plan_used:ratio", "{{window}}")).
			Thresholds(steps([]dashboard.Threshold{at(0.8, "orange"), at(0.95, "red")}))).
		WithPanel(statPanel("Resets in", "Time until each window resets.", "dtdurations", 4).
			WithTarget(promNow("cos:plan_time_to_reset:seconds", "{{window}}"))).
		WithPanel(statPanel("Burn, short",
			"Recent pace over the pace that lasts exactly until the reset: 15 minutes for the 5-hour window, 4 hours for the weekly one. Above 1 runs out before the reset.", "x", 4).
			WithTarget(promNow(`cos:plan_burn_ratio:15m{window="5h"} or cos:plan_burn_ratio:4h{window="7d"}`, "{{window}}")).
			Decimals(2).
			Thresholds(steps([]dashboard.Threshold{at(1, "orange"), at(3, "red")}))).
		WithPanel(statPanel("Burn, long",
			"The same over 1 hour for the 5-hour window and 24 hours for the weekly one.", "x", 4).
			WithTarget(promNow(`cos:plan_burn_ratio:1h{window="5h"} or cos:plan_burn_ratio:24h{window="7d"}`, "{{window}}")).
			Decimals(2).
			Thresholds(steps([]dashboard.Threshold{at(1, "orange"), at(1.5, "red")}))).
		WithPanel(statPanel("Runs out",
			"When the window runs out at the recent pace, if that is before it resets.", "dateTimeFromNow", 8).
			WithTarget(promNow("cos:plan_exhaustion:timestamp_seconds * 1000", "{{window}}")).
			NoValue("Lasts until the reset")).
		WithRow(dashboard.NewRowBuilder("History")).
		WithPanel(lines("Use", "Each window's use, from the status line readings.", "percentunit").
			WithTarget(promRange("max by (window) (cos_plan_used_ratio)", "{{window}}")).
			Min(0).Max(1)).
		WithPanel(lines("Burn ratio",
			"Recorded every 15 seconds while Prometheus runs. The dashed line at 1 is the pace that lasts until the reset.", "x").
			WithTarget(promRange(`cos:plan_burn_ratio:15m{window="5h"}`, "5h, 15 min")).
			WithTarget(promRange(`cos:plan_burn_ratio:1h{window="5h"}`, "5h, 1 h")).
			WithTarget(promRange(`cos:plan_burn_ratio:4h{window="7d"}`, "7d, 4 h")).
			WithTarget(promRange(`cos:plan_burn_ratio:24h{window="7d"}`, "7d, 24 h")).
			Min(0).
			Thresholds(steps([]dashboard.Threshold{at(1, "orange")})).
			ThresholdsStyle(common.NewGraphThresholdsStyleConfigBuilder().Mode(common.GraphThresholdsStyleModeDashed))).
		WithRow(dashboard.NewRowBuilder("Alerts")).
		WithPanel(tablePanel("Firing plan alerts",
			"Plan alerts firing now, as Alertmanager shows them: a slow burn is hidden while a fast one fires, and 80 % while 95 % fires.", 16, 6).
			WithTarget(promNow(FiringPlanAlerts, "").Format(prometheus.PromQueryFormatTable)).
			Transformations(columns("alertname", "Alert", "window", "Window", "severity", "Severity")).
			NoValue("No plan alerts firing")).
		WithPanel(note("The burn ratio is the recent pace over the pace that lasts exactly until the reset. "+
			"An alert needs it high over a long and a short lookback, and a status line reading from the last five minutes. "+
			"See *Your plan limit is an error budget* in the project's docs.", 8, 6))
}

func usage() *dashboard.DashboardBuilder {
	share := `sum(sum_over_time(` + tokens + `{type="cacheRead"}[$__range])) / sum(sum_over_time(` + tokens + `{type=~"input|cacheRead|cacheCreation"}[$__range]))`
	return base("cos-usage", "Usage",
		"Tokens, estimated cost and API latency from Claude Code's telemetry.").
		WithPanel(statPanel("Tokens", "All tokens in the time range: input, output and cache.", "short", 5).
			WithTarget(promNow(total(tokens, ""), ""))).
		WithPanel(statPanel("Output", "Tokens the model wrote.", "short", 5).
			WithTarget(promNow(total(tokens+`{type="output"}`, ""), ""))).
		WithPanel(statPanel("Cache reads", "Share of input tokens read from the prompt cache.", "percentunit", 5).
			WithTarget(promNow(share, ""))).
		WithPanel(statPanel("Cost", "Estimated by Claude Code's estimate at API prices. On a subscription this is what the same use would cost through the API.", "currencyUSD", 5).
			WithTarget(promNow(total(cost, ""), ""))).
		WithPanel(statPanel("Requests", "API requests Claude Code made to the model.", "short", 4).
			WithTarget(lokiNow(`sum(count_over_time(` + events("api_request") + ` [$__range]))`))).
		WithPanel(bars("Tokens by type", "short").
			WithTarget(promRange(perBucket(tokens, "type"), "{{type}}"))).
		WithPanel(bars("Estimated cost by model", "currencyUSD").
			WithTarget(promRange(perBucket(cost, "model"), "{{model}}"))).
		WithPanel(lines("API request duration", "Median and 95th percentile per model.", "ms").
			WithTarget(lokiRange(`quantile_over_time(0.5, `+events("api_request")+` | unwrap duration_ms | __error__="" [$__interval]) by (model)`, "p50 {{model}}")).
			WithTarget(lokiRange(`quantile_over_time(0.95, `+events("api_request")+` | unwrap duration_ms | __error__="" [$__interval]) by (model)`, "p95 {{model}}"))).
		WithPanel(lines("Time to first token", "95th percentile per model.", "ms").
			WithTarget(lokiRange(`quantile_over_time(0.95, `+events("api_request")+` | unwrap ttft_ms | __error__="" [$__interval]) by (model)`, "p95 {{model}}"))).
		WithPanel(tablePanel("Tokens by model and type", "", 24, 7).
			WithTarget(promNow(total(tokens, "model, type"), "").Format(prometheus.PromQueryFormatTable)).
			Transformations(columns("model", "Model", "type", "Type", "Value", "Tokens")))
}

func sessionsAndTools() *dashboard.DashboardBuilder {
	return base("cos-sessions-and-tools", "Sessions and tools",
		"Sessions, prompts, active time and tool use from Claude Code's telemetry.").
		WithPanel(statPanel("Sessions", "Sessions started.", "short", 4).
			WithTarget(promNow(total(sessions, ""), ""))).
		WithPanel(statPanel("Prompts", "Prompts the user sent.", "short", 4).
			WithTarget(lokiNow(`sum(count_over_time(` + events("user_prompt") + ` [$__range]))`))).
		WithPanel(statPanel("Active", "Time Claude Code was in active use, by the user or the CLI.", "s", 4).
			WithTarget(promNow(total(activeTime, ""), ""))).
		WithPanel(statPanel("Tool calls", "", "short", 4).
			WithTarget(lokiNow(`sum(count_over_time(` + events("tool_result") + ` [$__range]))`))).
		WithPanel(statPanel("Tools OK", "Share of tool calls that succeeded.", "percentunit", 4).
			WithTarget(lokiNow(`sum(count_over_time(` + events("tool_result") + ` | success="true" [$__range])) / sum(count_over_time(` + events("tool_result") + ` [$__range]))`)).
			Thresholds(dashboard.NewThresholdsConfigBuilder().Mode(dashboard.ThresholdsModeAbsolute).
				Steps([]dashboard.Threshold{{Color: "orange"}, at(0.9, "green")}))).
		WithPanel(statPanel("Edits kept", "Share of proposed file edits that were accepted.", "percentunit", 4).
			WithTarget(promNow(total(editDecisions+`{decision="accept"}`, "")+" / "+total(editDecisions, ""), ""))).
		WithPanel(bars("Active time", "s").
			WithTarget(promRange(perBucket(activeTime, "type"), "{{type}}"))).
		WithPanel(bars("Prompts", "short").
			WithTarget(lokiRange(`sum(count_over_time(`+events("user_prompt")+` [$__interval]))`, "prompts"))).
		WithPanel(bars("Tool calls by tool", "short").
			WithTarget(lokiRange(`sum by (tool_name) (count_over_time(`+events("tool_result")+` [$__interval]))`, "{{tool_name}}"))).
		WithPanel(lines("Tool duration", "95th percentile per tool.", "ms").
			WithTarget(lokiRange(`quantile_over_time(0.95, `+events("tool_result")+` | unwrap duration_ms | __error__="" [$__interval]) by (tool_name)`, "{{tool_name}}"))).
		WithPanel(tablePanel("Edit decisions", "Proposed file edits, by tool and decision.", 24, 7).
			WithTarget(promNow(total(editDecisions, "tool_name, decision"), "").Format(prometheus.PromQueryFormatTable)).
			Transformations(columns("tool_name", "Tool", "decision", "Decision", "Value", "Edits")))
}

func value() *dashboard.DashboardBuilder {
	costTotal := total(cost, "")
	return base("cos-value", "Value",
		"What Claude Code produced, and its estimated cost per unit.").
		WithPanel(statPanel("Added", "Lines of code added.", "short", 4).
			WithTarget(promNow(total(linesOfCode+`{type="added"}`, ""), ""))).
		WithPanel(statPanel("Removed", "Lines of code removed.", "short", 4).
			WithTarget(promNow(total(linesOfCode+`{type="removed"}`, ""), ""))).
		WithPanel(statPanel("Commits", "Commits Claude Code made.", "short", 4).
			WithTarget(promNow(total(commits, ""), ""))).
		WithPanel(statPanel("Per commit", "Estimated cost per commit.", "currencyUSD", 4).
			WithTarget(promNow(costTotal+" / "+total(commits, ""), ""))).
		WithPanel(statPanel("Per line", "Estimated cost per line added or removed.", "currencyUSD", 4).
			WithTarget(promNow(costTotal+" / "+total(linesOfCode, ""), "")).
			Decimals(3)).
		WithPanel(statPanel("Per hour", "Estimated cost per hour of active use.", "currencyUSD", 4).
			WithTarget(promNow(costTotal+" / ("+total(activeTime, "")+" / 3600)", ""))).
		WithPanel(bars("Lines of code", "short").
			WithTarget(promRange(perBucket(linesOfCode, "type"), "{{type}}"))).
		WithPanel(bars("Commits", "short").
			WithTarget(promRange("sum(sum_over_time("+commits+"[$__interval]))", "commits"))).
		WithPanel(note("Estimated cost is Claude Code's own figure at API prices. "+
			"On a subscription you do not pay it: it is what the same use would cost through the API.", 24, 3))
}
