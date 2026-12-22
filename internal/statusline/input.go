// Package statusline implements `cos statusline`: it reads the JSON Claude Code
// gives its status line command, keeps only the plan usage, prints a short line
// and sends the usage to the collector as gauges.
//
// It never fails the status line. Missing fields, broken JSON, a stopped
// collector or a timeout all still print a line and exit 0.
package statusline

import (
	"encoding/json"
	"errors"
	"time"
)

// Window is one plan usage window as reported by Claude Code.
type Window struct {
	Name     string // "5h" or "7d"
	Used     float64
	ResetsAt time.Time
}

// Input is the part of the status line JSON that cos uses. Everything else in
// the JSON, including session IDs and file paths, is never read.
type Input struct {
	Model   string
	Windows []Window
}

type rawWindow struct {
	UsedPercentage *float64 `json:"used_percentage"`
	ResetsAt       *float64 `json:"resets_at"`
}

type rawInput struct {
	Model struct {
		DisplayName string `json:"display_name"`
		ID          string `json:"id"`
	} `json:"model"`
	RateLimits struct {
		FiveHour *rawWindow `json:"five_hour"`
		SevenDay *rawWindow `json:"seven_day"`
	} `json:"rate_limits"`
}

// ErrNoInput means standard input was empty.
var ErrNoInput = errors.New("no input")

// Parse reads the status line JSON. It returns what it could read even when a
// window is missing or malformed; such a window is left out.
func Parse(data []byte) (Input, error) {
	if len(data) == 0 {
		return Input{}, ErrNoInput
	}
	var raw rawInput
	if err := json.Unmarshal(data, &raw); err != nil {
		return Input{}, err
	}
	in := Input{Model: raw.Model.DisplayName}
	if in.Model == "" {
		in.Model = raw.Model.ID
	}
	for _, w := range []struct {
		name string
		raw  *rawWindow
	}{{"5h", raw.RateLimits.FiveHour}, {"7d", raw.RateLimits.SevenDay}} {
		if w.raw == nil || w.raw.UsedPercentage == nil || w.raw.ResetsAt == nil {
			continue
		}
		used := *w.raw.UsedPercentage / 100
		if used < 0 || used > 1.5 || *w.raw.ResetsAt <= 0 || *w.raw.ResetsAt > 1e11 {
			continue
		}
		in.Windows = append(in.Windows, Window{
			Name:     w.name,
			Used:     used,
			ResetsAt: time.Unix(int64(*w.raw.ResetsAt), 0),
		})
	}
	return in, nil
}
