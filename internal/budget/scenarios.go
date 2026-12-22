package budget

import (
	"math"
	"time"
)

// Lookbacks are the burn-ratio lookbacks that the recording rules compute.
// Claude Code reports whole percents and updates only on redraw, so each
// lookback is long enough for a burn at its alert threshold to move use by
// several points (docs/adr/0006-plan-error-budget.md).
var Lookbacks = []time.Duration{5 * time.Minute, 15 * time.Minute, time.Hour, 4 * time.Hour, 24 * time.Hour}

// ProjectionLookback is the lookback used to project exhaustion for a window.
func ProjectionLookback(window string) time.Duration {
	if window == "7d" {
		return 4 * time.Hour
	}
	return 15 * time.Minute
}

// Point is one status line reading in a scenario, at time T from its start.
// A step with no Point has no reading.
type Point struct {
	T        time.Duration
	Used     float64
	ResetsAt time.Duration
}

// Eval is a moment in a scenario and the plan alerts expected to fire then.
type Eval struct {
	At     time.Duration
	Alerts []string
}

// Scenario is a plan usage history shared by the Go tests and the promtool
// tests generated from it, so both implementations are checked on the same data.
type Scenario struct {
	Name   string
	Window string
	Step   time.Duration
	Points []Point
	Evals  []Eval
}

// Samples converts the scenario's readings, with times counted from base.
func (s Scenario) Samples(base time.Time) []Sample {
	out := make([]Sample, 0, len(s.Points))
	for _, p := range s.Points {
		out = append(out, Sample{At: base.Add(p.T), Used: p.Used, ResetsAt: base.Add(p.ResetsAt)})
	}
	return out
}

// whole rounds down to a whole percent, as Claude Code reports use.
func whole(f float64) float64 { return math.Floor(f*100+1e-9) / 100 }

// series builds readings every step from 0 to end, with use given by f.
func series(step, end time.Duration, resetsAt func(time.Duration) time.Duration, used func(time.Duration) float64) []Point {
	var pts []Point
	for t := time.Duration(0); t <= end; t += step {
		pts = append(pts, Point{T: t, Used: used(t), ResetsAt: resetsAt(t)})
	}
	return pts
}

func fixed(d time.Duration) func(time.Duration) time.Duration {
	return func(time.Duration) time.Duration { return d }
}

func hours(t time.Duration) float64 { return t.Hours() }

// Scenarios returns the shared scenarios.
func Scenarios() []Scenario {
	m := time.Minute
	h := time.Hour
	return []Scenario{
		{
			// 20 % an hour uses the 5-hour window exactly by its reset.
			Name: "steady sustainable pace", Window: "5h", Step: m,
			Points: series(m, 150*m, fixed(5*h), func(t time.Duration) float64 { return whole(0.2 * hours(t)) }),
			Evals:  []Eval{{At: 60 * m}, {At: 150 * m}},
		},
		{
			// An hour at a steady pace, then two points a minute for 20 minutes.
			Name: "sprint", Window: "5h", Step: m,
			Points: series(m, 80*m, fixed(5*h), func(t time.Duration) float64 {
				if t <= 60*m {
					return whole(0.2 * hours(t))
				}
				return whole(0.2 + 0.02*(t-60*m).Minutes())
			}),
			// The slow-burn alert fires too, as in any multi-window setup;
			// Alertmanager inhibits it while the fast one fires.
			Evals: []Eval{{At: 62 * m}, {At: 80 * m, Alerts: []string{"PlanBudgetFastBurn", "PlanBudgetSlowBurn"}}},
		},
		{
			// 30 % an hour: faster than the budget allows, not a sprint.
			Name: "slow burn", Window: "5h", Step: m,
			Points: series(m, 100*m, fixed(5*h), func(t time.Duration) float64 { return whole(0.3 * hours(t)) }),
			Evals:  []Eval{{At: 30 * m}, {At: 100 * m, Alerts: []string{"PlanBudgetSlowBurn"}}},
		},
		{
			// Light use, then the window resets at 60 minutes and the first
			// reading of the new window is already 30 % (claude.ai use counts
			// too). Without the reset guard this would look like a sprint.
			Name: "reset during the lookback", Window: "5h", Step: m,
			Points: series(m, 70*m,
				func(t time.Duration) time.Duration {
					if t < 61*m {
						return 61 * m
					}
					return 61*m + 5*h
				},
				func(t time.Duration) float64 {
					if t < 61*m {
						return 0.02
					}
					return 0.30
				}),
			Evals: []Eval{{At: 64 * m}, {At: 70 * m}},
		},
		{
			// The sprint, then Claude Code is closed: no readings after 80
			// minutes, so the alert must clear once the last one is stale.
			Name: "idle with stale data", Window: "5h", Step: m,
			Points: series(m, 80*m, fixed(5*h), func(t time.Duration) float64 {
				if t <= 60*m {
					return whole(0.2 * hours(t))
				}
				return whole(0.2 + 0.02*(t-60*m).Minutes())
			}),
			Evals: []Eval{{At: 80 * m, Alerts: []string{"PlanBudgetFastBurn", "PlanBudgetSlowBurn"}}, {At: 92 * m}},
		},
		{
			// 2 % an hour against a sustainable 0.6 % an hour, for 30 hours,
			// with a reading only every 10 minutes: Prometheus forgets a
			// reading after 5, so the alert must fire within one reading.
			Name: "slow weekly burn", Window: "7d", Step: 10 * m,
			Points: series(10*m, 30*h, fixed(7*24*h), func(t time.Duration) float64 { return whole(0.02 * hours(t)) }),
			Evals:  []Eval{{At: 3 * h}, {At: 30*h + 3*m, Alerts: []string{"PlanBudgetWeeklyBurn"}}},
		},
		{
			// Use that is high but no longer rising.
			Name: "thresholds at 80 and 95", Window: "5h", Step: m,
			Points: series(m, 40*m, fixed(5*h), func(t time.Duration) float64 {
				if t < 20*m {
					return 0.81
				}
				return 0.96
			}),
			Evals: []Eval{{At: 15 * m, Alerts: []string{"PlanBudgetUsed80"}}, {At: 40 * m, Alerts: []string{"PlanBudgetUsed95"}}},
		},
		{
			// An idle session keeps redrawing 96 % after the window reset at
			// 30 minutes. The old window's use must not alert.
			Name: "readings after the reset", Window: "5h", Step: m,
			Points: series(m, 40*m, fixed(30*m), func(time.Duration) float64 { return 0.96 }),
			Evals:  []Eval{{At: 20 * m, Alerts: []string{"PlanBudgetUsed95"}}, {At: 35 * m}},
		},
		{
			// Two points a minute from 70 % until nothing is left at 15
			// minutes, then no more use. While use still rises with nothing
			// left the burn ratio is +Inf; once it stops there is no pace to
			// judge in the short lookbacks, and only the use alert remains.
			Name: "all used", Window: "5h", Step: m,
			Points: series(m, 30*m, fixed(5*h), func(t time.Duration) float64 { return min(1, whole(0.70+0.02*t.Minutes())) }),
			Evals: []Eval{
				{At: 16 * m, Alerts: []string{"PlanBudgetFastBurn", "PlanBudgetSlowBurn", "PlanBudgetUsed95"}},
				{At: 30 * m, Alerts: []string{"PlanBudgetUsed95"}},
			},
		},
	}
}
