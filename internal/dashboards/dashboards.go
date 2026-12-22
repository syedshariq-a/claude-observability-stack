// Package dashboards defines the stack's Grafana dashboards in Go with the
// Grafana Foundation SDK. `just generate` writes them to deploy/dashboards as
// JSON, which Grafana loads at start.
//
// They use the classic dashboard JSON model (schemaVersion 42), which the SDK
// marks deprecated in favour of its v2 model. Grafana 13 still loads the
// classic model from provisioned files, and so do older Grafana versions that
// people may already run, so the files work in either.
//
// Claude Code's counters are stored as deltas (docs/adr/0003), so every usage
// query sums samples with sum_over_time: over [$__range] for a total, and over
// [$__interval] for a bar per interval. rate() and increase() would be wrong.
package dashboards

import (
	"github.com/grafana/grafana-foundation-sdk/go/common"
	"github.com/grafana/grafana-foundation-sdk/go/dashboard"
	"github.com/grafana/grafana-foundation-sdk/go/loki"
	"github.com/grafana/grafana-foundation-sdk/go/prometheus"
	"github.com/grafana/grafana-foundation-sdk/go/stat"
	"github.com/grafana/grafana-foundation-sdk/go/table"
	"github.com/grafana/grafana-foundation-sdk/go/text"
	"github.com/grafana/grafana-foundation-sdk/go/timeseries"
)

// Data source UIDs, as provisioned in deploy/compose/grafana.
const (
	PrometheusUID = "prometheus"
	LokiUID       = "loki"
)

var (
	promDS = common.DataSourceRef{Type: new("prometheus"), Uid: new(PrometheusUID)}
	lokiDS = common.DataSourceRef{Type: new("loki"), Uid: new(LokiUID)}
)

// Bucket is the shortest interval a bar covers. Claude Code exports every
// minute or so, so shorter buckets would mostly be empty.
const Bucket = "1m"

// LokiSelector selects Claude Code's events in Loki: from the terminal
// (claude-code) and from the Claude desktop app (claude-code-desktop).
const LokiSelector = `{service_name=~"claude-code|claude-code-desktop"}`

// Dashboard is one generated dashboard and the file it is written to.
type Dashboard struct {
	File  string
	Model dashboard.Dashboard
}

// All builds every dashboard.
func All() ([]Dashboard, error) {
	builders := []struct {
		file  string
		build func() *dashboard.DashboardBuilder
	}{
		{"plan-budget.json", planBudget},
		{"usage.json", usage},
		{"sessions-and-tools.json", sessionsAndTools},
		{"value.json", value},
	}
	out := make([]Dashboard, 0, len(builders))
	for _, b := range builders {
		d, err := b.build().Build()
		if err != nil {
			return nil, err
		}
		number(&d)
		out = append(out, Dashboard{File: b.file, Model: d})
	}
	return out, nil
}

// number gives every panel an ID and every query a refId (A, B, ...), so the
// generated files are stable and each query can be told apart.
func number(d *dashboard.Dashboard) {
	id := uint32(0)
	for _, p := range d.Panels {
		id++
		switch {
		case p.RowPanel != nil:
			p.RowPanel.Id = id
		case p.Panel != nil:
			p.Panel.Id = new(id)
			for i, t := range p.Panel.Targets {
				ref := new(string(rune('A' + i)))
				switch q := t.(type) {
				case prometheus.Dataquery:
					q.RefId = ref
					p.Panel.Targets[i] = q
				case loki.Dataquery:
					q.RefId = ref
					p.Panel.Targets[i] = q
				}
			}
		}
	}
}

func base(uid, title, description string) *dashboard.DashboardBuilder {
	return dashboard.NewDashboardBuilder(title).
		Uid(uid).
		Description(description).
		Tags([]string{"claude-code", "claude-observability-stack"}).
		Editable().
		Timezone(common.TimeZoneBrowser).
		Refresh("1m").
		Time("now-6h", "now").
		Tooltip(dashboard.DashboardCursorSyncCrosshair)
}

// promRange is a Prometheus query drawn over time.
func promRange(expr, legend string) *prometheus.DataqueryBuilder {
	return prometheus.NewDataqueryBuilder().Datasource(promDS).Expr(expr).LegendFormat(legend).Range()
}

// promNow is a Prometheus query evaluated once, at the end of the time range.
func promNow(expr, legend string) *prometheus.DataqueryBuilder {
	return prometheus.NewDataqueryBuilder().Datasource(promDS).Expr(expr).LegendFormat(legend).Instant()
}

func lokiRange(expr, legend string) *loki.DataqueryBuilder {
	return loki.NewDataqueryBuilder().Datasource(lokiDS).Expr(expr).LegendFormat(legend).QueryType("range")
}

func lokiNow(expr string) *loki.DataqueryBuilder {
	return loki.NewDataqueryBuilder().Datasource(lokiDS).Expr(expr).QueryType("instant")
}

// events selects one Claude Code event in Loki.
func events(name string) string {
	return LokiSelector + ` | event_name="` + name + `"`
}

// total sums a delta counter over the dashboard's time range.
func total(metric, by string) string {
	if by == "" {
		return "sum(sum_over_time(" + metric + "[$__range]))"
	}
	return "sum by (" + by + ") (sum_over_time(" + metric + "[$__range]))"
}

// perBucket sums a delta counter per bar.
func perBucket(metric, by string) string {
	return "sum by (" + by + ") (sum_over_time(" + metric + "[$__interval]))"
}

func statPanel(title, description, unit string, w uint32) *stat.PanelBuilder {
	return stat.NewPanelBuilder().
		Title(title).
		Description(description).
		Unit(unit).
		Span(w).
		Height(4).
		GraphMode(common.BigValueGraphModeNone).
		ColorMode(common.BigValueColorModeValue).
		TextMode(common.BigValueTextModeAuto).
		// Side by side: stacked, a second series (the weekly window) falls
		// below the panel's height and is cut off.
		Orientation(common.VizOrientationVertical).
		ReduceOptions(common.NewReduceDataOptionsBuilder().Calcs([]string{"lastNotNull"})).
		Thresholds(steps(nil))
}

// bars is a half-width stacked bar chart, a bar per interval.
func bars(title, unit string) *timeseries.PanelBuilder {
	return timeseries.NewPanelBuilder().
		Title(title).
		Unit(unit).
		Span(12).
		Height(8).
		Interval(Bucket).
		Min(0).
		DrawStyle(common.GraphDrawStyleBars).
		FillOpacity(80).
		LineWidth(1).
		Stacking(common.NewStackingConfigBuilder().Mode(common.StackingModeNormal)).
		Legend(common.NewVizLegendOptionsBuilder().ShowLegend(true).DisplayMode(common.LegendDisplayModeList).Placement(common.LegendPlacementBottom))
}

// lines is a half-width line chart.
func lines(title, description, unit string) *timeseries.PanelBuilder {
	return timeseries.NewPanelBuilder().
		Title(title).
		Description(description).
		Unit(unit).
		Span(12).
		Height(8).
		Interval(Bucket).
		LineWidth(2).
		FillOpacity(10).
		SpanNulls(common.BoolOrFloat64{Bool: new(false)}).
		Legend(common.NewVizLegendOptionsBuilder().ShowLegend(true).DisplayMode(common.LegendDisplayModeList).Placement(common.LegendPlacementBottom))
}

func tablePanel(title, description string, w, h uint32) *table.PanelBuilder {
	return table.NewPanelBuilder().Title(title).Description(description).Span(w).Height(h)
}

func note(content string, w, h uint32) *text.PanelBuilder {
	return text.NewPanelBuilder().Content(content).Mode(text.TextModeMarkdown).Span(w).Height(h).Transparent(true)
}

// steps builds absolute thresholds: the base color green, then each value
// and its color.
func steps(at []dashboard.Threshold) *dashboard.ThresholdsConfigBuilder {
	all := append([]dashboard.Threshold{{Color: "green"}}, at...)
	return dashboard.NewThresholdsConfigBuilder().Mode(dashboard.ThresholdsModeAbsolute).Steps(all)
}

func at(v float64, color string) dashboard.Threshold {
	return dashboard.Threshold{Value: new(v), Color: color}
}

// columns keeps only the named table columns, in that order, and renames
// them: each pair is a field name and its header.
func columns(pairs ...string) []dashboard.DataTransformerConfig {
	var names []string
	index := map[string]any{}
	rename := map[string]any{}
	for i := 0; i+1 < len(pairs); i += 2 {
		names = append(names, pairs[i])
		index[pairs[i]] = i / 2
		rename[pairs[i]] = pairs[i+1]
	}
	return []dashboard.DataTransformerConfig{
		{Id: "filterFieldsByName", Options: map[string]any{"include": map[string]any{"names": names}}},
		{Id: "organize", Options: map[string]any{"indexByName": index, "renameByName": rename}},
	}
}
