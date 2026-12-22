// Package budget treats a plan usage window as an error budget. The same maths
// is written as Prometheus recording rules in deploy/rules; tests run shared
// scenarios through both, so the status line, `cos report` and the alerts agree.
//
// For a window with used fraction u (0 to 1) and reset time R, at time now:
//
//	remaining budget  b = 1 - u
//	time to reset     T = R - now
//	sustainable rate  s = b / T      (uses exactly the rest of the budget by R)
//	observed rate     r = (u - min u over the lookback) / lookback
//	burn ratio          = r / s      (above 1: the budget runs out before R)
//	exhaustion          = now + b / r, shown only when it comes before R
//
// The observed rate counts only samples with the current reset time, so a
// reset never looks like negative usage.
package budget

import (
	"time"
)

// Staleness is how old the latest reading may be before it no longer counts,
// the same five minutes Prometheus uses for an instant query.
const Staleness = 5 * time.Minute

// Sample is one reading of a plan window.
type Sample struct {
	At       time.Time
	Used     float64 // fraction used, 0 to 1
	ResetsAt time.Time
}

// Remaining is the unused fraction of the window, never below zero.
func Remaining(used float64) float64 {
	return max(0, 1-used)
}

// TimeToReset is how long until the window resets, never below zero.
func TimeToReset(resetsAt, now time.Time) time.Duration {
	return max(0, resetsAt.Sub(now))
}

// SustainableRate is the fraction per hour that would use exactly the remaining
// budget by the reset. ok is false when the window has already reset.
func SustainableRate(used float64, resetsAt, now time.Time) (perHour float64, ok bool) {
	t := TimeToReset(resetsAt, now)
	if t <= 0 {
		return 0, false
	}
	return Remaining(used) / t.Hours(), true
}

// ObservedRate is the rise in use over the lookback ending at now, in fraction
// per hour, measured as (latest - lowest) / lookback. Like a Prometheus range,
// the lookback includes now and excludes its start. ok is false when the latest
// reading is Staleness old or more, or when the reset time changed within the
// lookback.
func ObservedRate(samples []Sample, now time.Time, lookback time.Duration) (perHour float64, ok bool) {
	var latest *Sample
	lowest := 2.0
	var reset time.Time
	for i := range samples {
		s := &samples[i]
		if s.At.After(now) || now.Sub(s.At) >= lookback {
			continue
		}
		if reset.IsZero() {
			reset = s.ResetsAt
		} else if !s.ResetsAt.Equal(reset) {
			return 0, false
		}
		if latest == nil || s.At.After(latest.At) {
			latest = s
		}
		lowest = min(lowest, s.Used)
	}
	if latest == nil || lookback <= 0 || now.Sub(latest.At) >= Staleness {
		return 0, false
	}
	return (latest.Used - lowest) / lookback.Hours(), true
}

// BurnRatio is the observed rate over the sustainable rate. ok is false when
// either is unknown. A window with nothing left burns at +Inf if still in use,
// and has no burn ratio if not.
func BurnRatio(samples []Sample, now time.Time, lookback time.Duration) (ratio float64, ok bool) {
	latest, found := LatestAt(samples, now)
	if !found {
		return 0, false
	}
	observed, ok := ObservedRate(samples, now, lookback)
	if !ok {
		return 0, false
	}
	sustainable, ok := SustainableRate(latest.Used, latest.ResetsAt, now)
	if !ok {
		return 0, false
	}
	if sustainable == 0 {
		if observed > 0 {
			return inf(), true
		}
		return 0, false // nothing left and nothing used: no pace to judge
	}
	return observed / sustainable, true
}

// Exhaustion is when the budget runs out at the observed rate. ok is false when
// the rate is unknown or zero, or when that time is not before the reset.
func Exhaustion(samples []Sample, now time.Time, lookback time.Duration) (at time.Time, ok bool) {
	latest, found := LatestAt(samples, now)
	if !found {
		return time.Time{}, false
	}
	observed, ok := ObservedRate(samples, now, lookback)
	if !ok || observed <= 0 {
		return time.Time{}, false
	}
	at = now.Add(time.Duration(Remaining(latest.Used) / observed * float64(time.Hour)))
	if !at.Before(latest.ResetsAt) {
		return time.Time{}, false
	}
	return at, true
}

// Latest returns the most recent sample.
func Latest(samples []Sample) (Sample, bool) {
	var out Sample
	found := false
	for _, s := range samples {
		if !found || s.At.After(out.At) {
			out, found = s, true
		}
	}
	return out, found
}

// LatestAt returns the most recent sample taken no later than now.
func LatestAt(samples []Sample, now time.Time) (Sample, bool) {
	var out Sample
	found := false
	for _, s := range samples {
		if !s.At.After(now) && (!found || s.At.After(out.At)) {
			out, found = s, true
		}
	}
	return out, found
}

func inf() float64 {
	var zero float64
	return 1 / zero
}
