package budget

import (
	"math"
	"slices"
	"testing"
	"time"
)

var t0 = time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)

func at(minutes float64) time.Time { return t0.Add(time.Duration(minutes * float64(time.Minute))) }

func TestSustainableRate(t *testing.T) {
	// 40 % used with 2 h left: 60 % over 2 h is 30 % an hour.
	got, ok := SustainableRate(0.4, at(120), at(0))
	if !ok || math.Abs(got-0.3) > 1e-9 {
		t.Errorf("got %v %v", got, ok)
	}
	if _, ok := SustainableRate(0.4, at(0), at(1)); ok {
		t.Error("a window past its reset has no sustainable rate")
	}
}

func TestObservedRate(t *testing.T) {
	reset := at(300)
	s := []Sample{
		{at(-20), 0.10, reset}, // outside a 15 m lookback
		{at(-14), 0.20, reset},
		{at(-5), 0.25, reset},
		{at(0), 0.30, reset},
	}
	got, ok := ObservedRate(s, at(0), 15*time.Minute)
	// (0.30 - 0.20) over a quarter hour
	if !ok || math.Abs(got-0.4) > 1e-9 {
		t.Errorf("got %v %v", got, ok)
	}

	withReset := append([]Sample{}, s...)
	withReset[2].ResetsAt = at(10)
	if _, ok := ObservedRate(withReset, at(0), 15*time.Minute); ok {
		t.Error("a reset inside the lookback must make the rate unknown")
	}
	if _, ok := ObservedRate(s, at(60), 15*time.Minute); ok {
		t.Error("no samples in the lookback must make the rate unknown")
	}
}

func TestBurnRatioAndExhaustion(t *testing.T) {
	reset := at(120)
	// 10 points in 15 minutes is 40 %/h; sustainable is 50 % over 2 h = 25 %/h.
	s := []Sample{{at(-14), 0.40, reset}, {at(0), 0.50, reset}}
	ratio, ok := BurnRatio(s, at(0), 15*time.Minute)
	if !ok || math.Abs(ratio-1.6) > 1e-9 {
		t.Errorf("ratio %v %v", ratio, ok)
	}
	ex, ok := Exhaustion(s, at(0), 15*time.Minute)
	// 50 % left at 40 %/h is 75 minutes, before the reset at 120.
	if !ok || !ex.Equal(at(75)) {
		t.Errorf("exhaustion %v %v", ex, ok)
	}

	slow := []Sample{{at(-14), 0.45, reset}, {at(0), 0.46, reset}}
	if _, ok := Exhaustion(slow, at(0), 15*time.Minute); ok {
		t.Error("no exhaustion when the budget lasts past the reset")
	}
	full := []Sample{{at(-14), 0.99, reset}, {at(0), 1.0, reset}}
	if r, ok := BurnRatio(full, at(0), 15*time.Minute); !ok || !math.IsInf(r, 1) {
		t.Errorf("an exhausted window still in use burns at +Inf, got %v", r)
	}
	idle := []Sample{{at(-14), 1.0, reset}, {at(0), 1.0, reset}}
	if r, ok := BurnRatio(idle, at(0), 15*time.Minute); ok {
		t.Errorf("an exhausted window no longer in use has no burn ratio, got %v", r)
	}
}

// TestWorkedExample checks the numbers in docs/concepts/plan-error-budget.md.
func TestWorkedExample(t *testing.T) {
	now := time.Date(2026, 12, 22, 14, 0, 0, 0, time.UTC)
	reset := now.Add(150 * time.Minute)
	ago := func(m int) time.Time { return now.Add(-time.Duration(m) * time.Minute) }
	s := []Sample{
		{ago(59), 0.10, reset}, {ago(14), 0.31, reset}, {ago(9), 0.35, reset}, {ago(4), 0.36, reset}, {now, 0.40, reset},
	}
	for lb, want := range map[time.Duration]float64{15 * time.Minute: 1.5, 5 * time.Minute: 2.0, time.Hour: 1.25} {
		if got, ok := BurnRatio(s, now, lb); !ok || math.Abs(got-want) > 1e-9 {
			t.Errorf("burn ratio over %s = %v, want %v", lb, got, want)
		}
	}
	if ex, ok := Exhaustion(s, now, 15*time.Minute); !ok || ex.Sub(now).Round(time.Minute) != 100*time.Minute {
		t.Errorf("exhaustion in %v, want 1h40m", ex.Sub(now))
	}

	later := now.Add(5 * time.Minute)
	s = append(slices.Clip(s), Sample{now.Add(time.Minute), 0.40, reset}, Sample{later, 0.52, reset})
	if got, _ := BurnRatio(s, later, 5*time.Minute); math.Abs(got-7.25) > 1e-9 {
		t.Errorf("sprint burn ratio over 5m = %v, want 7.25", got)
	}
	if got, _ := BurnRatio(s, later, 15*time.Minute); math.Abs(got-3.4236) > 1e-4 {
		t.Errorf("sprint burn ratio over 15m = %v, want 3.42", got)
	}
	if ex, ok := Exhaustion(s, later, 15*time.Minute); !ok || ex.Sub(later).Round(time.Minute) != 42*time.Minute {
		t.Errorf("sprint exhaustion in %v, want 42m", ex.Sub(later))
	}
}
