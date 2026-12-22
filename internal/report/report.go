// Package report summarizes Claude Code's usage and the plan windows from
// what Prometheus holds: today, this week, and the plan budgets now.
package report

import (
	"cmp"
	"context"
	"fmt"
	"math"
	"slices"
	"time"

	"github.com/syedshariq-a/claude-observability-stack/internal/prom"
)

// Querier runs instant PromQL queries. prom.Client is one.
type Querier interface {
	Query(ctx context.Context, query string, at time.Time) (prom.Vector, error)
}

const (
	tokensMetric = "claude_code_token_usage_tokens_total"
	costMetric   = "claude_code_cost_usage_USD_total"
)

// firingPlanAlerts is the dashboards' query (dashboards.FiringPlanAlerts): the
// firing plan alerts, less those Alertmanager's inhibit rules hide.
const firingPlanAlerts = `ALERTS{component="plan-budget", alertstate="firing"}
unless on (alertname, window) label_replace(ALERTS{alertname="PlanBudgetFastBurn", alertstate="firing"}, "alertname", "PlanBudgetSlowBurn", "", "")
unless on (alertname, window) label_replace(ALERTS{alertname="PlanBudgetUsed95", alertstate="firing"}, "alertname", "PlanBudgetUsed80", "", "")`

// Report is everything cos report shows.
type Report struct {
	At      time.Time `json:"at"`
	Periods []Period  `json:"periods"`
	Plan    []Window  `json:"plan"`
	Firing  []Alert   `json:"firing_alerts"`
}

// Period is Claude Code's usage from Since until the report's time.
type Period struct {
	Name   string    `json:"name"`
	Since  time.Time `json:"since"`
	Tokens Tokens    `json:"tokens"`
	// CacheHitRatio is the share of input tokens read from the cache:
	// cache reads over input, cache reads and cache writes. Nil with no input.
	CacheHitRatio *float64 `json:"cache_hit_ratio"`
	// CostUSD is what the tokens would cost at API prices, as Claude Code
	// estimates it. Plan subscribers do not pay it.
	CostUSD float64 `json:"cost_usd"`
	Models  []Model `json:"models"`
}

// Tokens counts tokens by type.
type Tokens struct {
	Input         float64 `json:"input"`
	Output        float64 `json:"output"`
	CacheRead     float64 `json:"cache_read"`
	CacheCreation float64 `json:"cache_creation"`
}

// Total is all tokens of every type.
func (t Tokens) Total() float64 { return t.Input + t.Output + t.CacheRead + t.CacheCreation }

func (t *Tokens) add(typ string, v float64) {
	switch typ {
	case "input":
		t.Input += v
	case "output":
		t.Output += v
	case "cacheRead":
		t.CacheRead += v
	case "cacheCreation":
		t.CacheCreation += v
	}
}

// Model is one model's share of a period.
type Model struct {
	Model   string  `json:"model"`
	Tokens  Tokens  `json:"tokens"`
	CostUSD float64 `json:"cost_usd"`
}

// Window is a plan window's budget now. Pointers are nil when unknown.
type Window struct {
	Name     string    `json:"window"`
	Used     float64   `json:"used_ratio"`
	ResetsAt time.Time `json:"resets_at"`
	// ReadingAge is how old the latest reading is.
	ReadingAgeSeconds float64 `json:"reading_age_seconds"`
	// BurnShort and BurnLong are the burn ratios over 15 minutes and 1 hour
	// (5-hour window) or 4 and 24 hours (weekly window). An exhausted window
	// still in use burns infinitely; that is reported as AllUsed.
	BurnShort *float64 `json:"burn_ratio_short"`
	BurnLong  *float64 `json:"burn_ratio_long"`
	AllUsed   bool     `json:"all_used"`
	// RunsOutAt is when the window runs out at the recent pace, if that is
	// before it resets.
	RunsOutAt *time.Time `json:"runs_out_at"`
}

// Alert is a firing plan alert.
type Alert struct {
	Name   string `json:"alertname"`
	Window string `json:"window"`
}

// Build queries Prometheus and assembles the report for now, with days and
// weeks in now's time zone. Weeks start on Monday.
func Build(ctx context.Context, q Querier, now time.Time) (Report, error) {
	r := Report{At: now, Periods: []Period{}, Plan: []Window{}, Firing: []Alert{}}
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	monday := today.AddDate(0, 0, -((int(today.Weekday()) + 6) % 7))
	for _, p := range []struct {
		name  string
		since time.Time
	}{{"today", today}, {"this week", monday}} {
		period, err := usage(ctx, q, now, p.name, p.since)
		if err != nil {
			return Report{}, err
		}
		r.Periods = append(r.Periods, period)
	}
	var err error
	if r.Plan, err = plan(ctx, q, now); err != nil {
		return Report{}, err
	}
	v, err := q.Query(ctx, firingPlanAlerts, now)
	if err != nil {
		return Report{}, err
	}
	for _, s := range v {
		r.Firing = append(r.Firing, Alert{Name: s.Labels["alertname"], Window: s.Labels["window"]})
	}
	slices.SortFunc(r.Firing, func(a, b Alert) int {
		return cmp.Or(cmp.Compare(a.Window, b.Window), cmp.Compare(a.Name, b.Name))
	})
	return r, nil
}

func usage(ctx context.Context, q Querier, now time.Time, name string, since time.Time) (Period, error) {
	p := Period{Name: name, Since: since, Models: []Model{}}
	// Claude Code sends deltas, so a total is the sum of the samples
	// (docs/adr/0003). The range ends at now and starts at since.
	rng := fmt.Sprintf("[%ds]", max(1, int(now.Sub(since).Seconds())))
	models := map[string]*Model{}
	model := func(name string) *Model {
		if models[name] == nil {
			models[name] = &Model{Model: name}
		}
		return models[name]
	}
	v, err := q.Query(ctx, "sum by (model, type) (sum_over_time("+tokensMetric+rng+"))", now)
	if err != nil {
		return Period{}, err
	}
	for _, s := range v {
		p.Tokens.add(s.Labels["type"], s.Value)
		model(s.Labels["model"]).Tokens.add(s.Labels["type"], s.Value)
	}
	v, err = q.Query(ctx, "sum by (model) (sum_over_time("+costMetric+rng+"))", now)
	if err != nil {
		return Period{}, err
	}
	for _, s := range v {
		p.CostUSD += s.Value
		model(s.Labels["model"]).CostUSD += s.Value
	}
	if in := p.Tokens.Input + p.Tokens.CacheRead + p.Tokens.CacheCreation; in > 0 {
		p.CacheHitRatio = new(p.Tokens.CacheRead / in)
	}
	for _, m := range models {
		p.Models = append(p.Models, *m)
	}
	slices.SortFunc(p.Models, func(a, b Model) int {
		return cmp.Or(cmp.Compare(b.Tokens.Total(), a.Tokens.Total()), cmp.Compare(b.CostUSD, a.CostUSD), cmp.Compare(a.Model, b.Model))
	})
	return p, nil
}

func plan(ctx context.Context, q Querier, now time.Time) ([]Window, error) {
	byWindow := func(query string) (map[string]float64, error) {
		v, err := q.Query(ctx, query, now)
		if err != nil {
			return nil, err
		}
		m := map[string]float64{}
		for _, s := range v {
			m[s.Labels["window"]] = s.Value
		}
		return m, nil
	}
	queries := []string{
		"cos:plan_used:ratio",
		"cos:plan_resets_at:seconds",
		"cos:plan_reading_age:seconds",
		`cos:plan_burn_ratio:15m{window="5h"} or cos:plan_burn_ratio:4h{window="7d"}`,
		`cos:plan_burn_ratio:1h{window="5h"} or cos:plan_burn_ratio:24h{window="7d"}`,
		"cos:plan_exhaustion:timestamp_seconds",
	}
	res := make([]map[string]float64, len(queries))
	for i, query := range queries {
		m, err := byWindow(query)
		if err != nil {
			return nil, err
		}
		res[i] = m
	}
	used, resets, age, short, long, exhaustion := res[0], res[1], res[2], res[3], res[4], res[5]
	out := []Window{}
	for _, name := range []string{"5h", "7d"} {
		u, ok := used[name]
		if !ok {
			continue
		}
		w := Window{Name: name, Used: u, ReadingAgeSeconds: age[name]}
		if r, ok := resets[name]; ok {
			w.ResetsAt = unix(r)
		}
		for _, b := range []struct {
			from map[string]float64
			to   **float64
		}{{short, &w.BurnShort}, {long, &w.BurnLong}} {
			if v, ok := b.from[name]; ok {
				if math.IsInf(v, 1) {
					w.AllUsed = true
					continue
				}
				*b.to = new(v)
			}
		}
		if u >= 1 {
			w.AllUsed = true
		}
		if e, ok := exhaustion[name]; ok {
			w.RunsOutAt = new(unix(e))
		}
		out = append(out, w)
	}
	return out, nil
}

func unix(sec float64) time.Time {
	s, frac := math.Modf(sec)
	return time.Unix(int64(s), int64(frac*1e9)).UTC()
}
