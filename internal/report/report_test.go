package report

import (
	"bytes"
	"context"
	"flag"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/syedshariq-a/claude-observability-stack/internal/dashboards"
	"github.com/syedshariq-a/claude-observability-stack/internal/prom"
)

var update = flag.Bool("update", false, "rewrite the golden files")

// fake answers the queries a report makes. A query it does not know fails
// the test, so the queries below are the full list.
type fake struct {
	t       *testing.T
	known   map[string]bool
	answers map[string]prom.Vector
}

func (f fake) Query(_ context.Context, q string, _ time.Time) (prom.Vector, error) {
	if !f.known[q] {
		f.t.Errorf("unexpected query %q", q)
	}
	return f.answers[q], nil
}

func queries(today, week string) map[string]bool {
	m := map[string]bool{
		"cos:plan_used:ratio":                   true,
		"cos:plan_resets_at:seconds":            true,
		"cos:plan_reading_age:seconds":          true,
		"cos:plan_exhaustion:timestamp_seconds": true,
		`cos:plan_burn_ratio:15m{window="5h"} or cos:plan_burn_ratio:4h{window="7d"}`: true,
		`cos:plan_burn_ratio:1h{window="5h"} or cos:plan_burn_ratio:24h{window="7d"}`: true,
		firingPlanAlerts: true,
	}
	for _, r := range []string{today, week} {
		m["sum by (model, type) (sum_over_time(claude_code_token_usage_tokens_total["+r+"]))"] = true
		m["sum by (model) (sum_over_time(claude_code_cost_usage_USD_total["+r+"]))"] = true
	}
	return m
}

func s(v float64, labels ...string) prom.Sample {
	l := map[string]string{}
	for i := 0; i+1 < len(labels); i += 2 {
		l[labels[i]] = labels[i+1]
	}
	return prom.Sample{Labels: l, Value: v}
}

// kv is a query and its answer.
type kv struct {
	q string
	v prom.Vector
}

func tokens(rng string, samples ...prom.Sample) kv {
	return kv{"sum by (model, type) (sum_over_time(claude_code_token_usage_tokens_total[" + rng + "]))", samples}
}

func cost(rng string, samples ...prom.Sample) kv {
	return kv{"sum by (model) (sum_over_time(claude_code_cost_usage_USD_total[" + rng + "]))", samples}
}

func answers(kvs ...kv) map[string]prom.Vector {
	m := map[string]prom.Vector{}
	for _, a := range kvs {
		m[a.q] = a.v
	}
	return m
}

var dubai = time.FixedZone("+04", 4*3600)

func TestGolden(t *testing.T) {
	// Tuesday 15:04:05 at +04: today began 54245 s ago, Monday 140645 s ago.
	tuesday := time.Date(2026, 12, 22, 15, 4, 5, 0, dubai)
	// Monday 09:30:00: today and this week both began 34200 s ago.
	monday := time.Date(2026, 12, 21, 9, 30, 0, 0, dubai)
	opus, haiku := "claude-opus-5-5", "claude-haiku-5-5"
	at := func(base time.Time, d time.Duration) float64 { return float64(base.Add(d).Unix()) }

	tests := []struct {
		name    string
		now     time.Time
		known   map[string]bool
		answers map[string]prom.Vector
	}{
		{
			name:  "busy",
			now:   tuesday,
			known: queries("54245s", "140645s"),
			answers: answers(
				tokens("54245s",
					s(1200, "model", opus, "type", "input"), s(45600, "model", opus, "type", "output"),
					s(1100000, "model", opus, "type", "cacheRead"), s(80200, "model", opus, "type", "cacheCreation"),
					s(300, "model", haiku, "type", "input"), s(2100, "model", haiku, "type", "output"),
				),
				cost("54245s", s(11.9, "model", opus), s(0.44, "model", haiku)),
				tokens("140645s",
					s(5200, "model", opus, "type", "input"), s(210000, "model", opus, "type", "output"),
					s(7400000, "model", opus, "type", "cacheRead"), s(390000, "model", opus, "type", "cacheCreation"),
					s(900, "model", haiku, "type", "input"), s(6300, "model", haiku, "type", "output"),
				),
				cost("140645s", s(81.25, "model", opus), s(1.3, "model", haiku)),
				kv{"cos:plan_used:ratio", prom.Vector{s(0.42, "window", "5h"), s(0.2, "window", "7d")}},
				kv{"cos:plan_resets_at:seconds", prom.Vector{s(at(tuesday, 2*time.Hour+10*time.Minute), "window", "5h"), s(at(tuesday, 4*24*time.Hour+3*time.Hour), "window", "7d")}},
				kv{"cos:plan_reading_age:seconds", prom.Vector{s(12, "window", "5h"), s(12, "window", "7d")}},
				kv{`cos:plan_burn_ratio:15m{window="5h"} or cos:plan_burn_ratio:4h{window="7d"}`, prom.Vector{s(3.6, "window", "5h"), s(0.9, "window", "7d")}},
				kv{`cos:plan_burn_ratio:1h{window="5h"} or cos:plan_burn_ratio:24h{window="7d"}`, prom.Vector{s(1.25, "window", "5h")}},
				kv{"cos:plan_exhaustion:timestamp_seconds", prom.Vector{s(at(tuesday, 36*time.Minute), "window", "5h"), s(at(tuesday, 35*time.Hour), "window", "7d")}},
				kv{firingPlanAlerts, prom.Vector{s(1, "alertname", "PlanBudgetFastBurn", "window", "5h")}},
			),
		},
		{
			name:  "quiet",
			now:   tuesday,
			known: queries("54245s", "140645s"),
		},
		{
			name:  "all_used_on_monday",
			now:   monday,
			known: queries("34200s", "34200s"),
			answers: answers(
				tokens("34200s", s(500, "model", opus, "type", "input"), s(900, "model", opus, "type", "output")),
				cost("34200s", s(0.12, "model", opus), s(0.01, "model", "")),
				kv{"cos:plan_used:ratio", prom.Vector{s(1, "window", "5h"), s(0.61, "window", "7d")}},
				kv{"cos:plan_resets_at:seconds", prom.Vector{s(at(monday, 40*time.Minute), "window", "5h"), s(at(monday, -time.Minute), "window", "7d")}},
				kv{"cos:plan_reading_age:seconds", prom.Vector{s(30, "window", "5h"), s(30, "window", "7d")}},
				kv{`cos:plan_burn_ratio:15m{window="5h"} or cos:plan_burn_ratio:4h{window="7d"}`, prom.Vector{s(math.Inf(1), "window", "5h")}},
				kv{firingPlanAlerts, prom.Vector{
					s(1, "alertname", "PlanBudgetUsed95", "window", "5h"),
					s(1, "alertname", "PlanBudgetFastBurn", "window", "5h"),
				}},
			),
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			r, err := Build(t.Context(), fake{t, tc.known, tc.answers}, tc.now)
			if err != nil {
				t.Fatal(err)
			}
			var text, js bytes.Buffer
			if err := r.WriteText(&text); err != nil {
				t.Fatal(err)
			}
			if err := r.WriteJSON(&js); err != nil {
				t.Fatal(err)
			}
			golden(t, tc.name+".txt", text.Bytes())
			golden(t, tc.name+".json", js.Bytes())
		})
	}
}

func golden(t *testing.T, name string, got []byte) {
	t.Helper()
	path := filepath.Join("testdata", name)
	if *update {
		if err := os.WriteFile(path, got, 0o644); err != nil { //nolint:gosec // test data is public
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Errorf("%s differs; run go test ./internal/report -update and review the diff\ngot:\n%s", name, got)
	}
}

func TestSameAlertQueryAsTheDashboard(t *testing.T) {
	if firingPlanAlerts != dashboards.FiringPlanAlerts {
		t.Error("the report and the plan dashboard must list the same alerts")
	}
}

func TestCount(t *testing.T) {
	for v, want := range map[float64]string{0: "0", 999: "999", 1000: "1.0k", 12345: "12.3k", 4.56e6: "4.56M", 2.1e9: "2.10B"} {
		if got := Count(v); got != want {
			t.Errorf("Count(%v) = %s, want %s", v, got, want)
		}
	}
}
