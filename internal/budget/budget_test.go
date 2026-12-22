package budget

import (
	"math"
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
	s := []Sample{{at(-15), 0.40, reset}, {at(0), 0.50, reset}}
	ratio, ok := BurnRatio(s, at(0), 15*time.Minute)
	if !ok || math.Abs(ratio-1.6) > 1e-9 {
		t.Errorf("ratio %v %v", ratio, ok)
	}
	ex, ok := Exhaustion(s, at(0), 15*time.Minute)
	// 50 % left at 40 %/h is 75 minutes, before the reset at 120.
	if !ok || !ex.Equal(at(75)) {
		t.Errorf("exhaustion %v %v", ex, ok)
	}

	slow := []Sample{{at(-15), 0.45, reset}, {at(0), 0.46, reset}}
	if _, ok := Exhaustion(slow, at(0), 15*time.Minute); ok {
		t.Error("no exhaustion when the budget lasts past the reset")
	}
	full := []Sample{{at(-15), 0.99, reset}, {at(0), 1.0, reset}}
	if r, ok := BurnRatio(full, at(0), 15*time.Minute); !ok || !math.IsInf(r, 1) {
		t.Errorf("an exhausted window still in use burns at +Inf, got %v", r)
	}
}
