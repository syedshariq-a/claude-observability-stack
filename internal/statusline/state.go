package statusline

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"

	"github.com/syedshariq-a/claude-observability-stack/internal/budget"
)

// resetTolerance is how far apart two reset times may be and still count as the
// same window. Claude Code has reported the same value every time so far; this
// keeps a second of jitter from looking like a reset.
const resetTolerance = time.Minute

// historyKeep is how much history the state file keeps per window, enough for
// the longest projection lookback (4 hours, for the weekly window).
const historyKeep = 4*time.Hour + 5*time.Minute

// State is what cos keeps between status line runs, in one small JSON file
// shared by every Claude Code session on the machine.
type State struct {
	Windows map[string][]budget.Sample `json:"windows"`
	// Sent is the last value sent per window, and when.
	Sent   map[string]budget.Sample `json:"sent"`
	Alerts AlertCache               `json:"alerts"`
}

// AlertCache holds the names of firing plan alerts, as last read from Alertmanager.
type AlertCache struct {
	Checked time.Time `json:"checked"`
	Firing  []string  `json:"firing"`
}

// LoadState reads the state file. A missing or unreadable file gives an empty state.
func LoadState(path string) State {
	st := State{}
	if data, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(data, &st)
	}
	if st.Windows == nil {
		st.Windows = map[string][]budget.Sample{}
	}
	if st.Sent == nil {
		st.Sent = map[string]budget.Sample{}
	}
	return st
}

// Save writes the state file atomically, so a concurrent reader sees either the
// old file or the new one.
func (st State) Save(path string) error {
	data, err := json.Marshal(st)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".state-*")
	if err != nil {
		return err
	}
	_, werr := tmp.Write(data)
	cerr := tmp.Close()
	if err := errors.Join(werr, cerr); err != nil {
		_ = os.Remove(tmp.Name())
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// Merge adds a reading to the window's history and returns the window's value
// after merging. Several Claude Code sessions report the same account-wide
// window, and an idle one can redraw with an older, lower number. So:
//
//   - a later reset time starts a new window and drops the old history;
//   - an earlier reset time is a stale reading and is ignored;
//   - for the same reset time, use never goes down.
func (st State) Merge(w Window, now time.Time) Window {
	hist := st.Windows[w.Name]
	latest, found := budget.Latest(hist)
	switch {
	case !found || w.ResetsAt.After(latest.ResetsAt.Add(resetTolerance)):
		hist = nil
	case w.ResetsAt.Before(latest.ResetsAt.Add(-resetTolerance)):
		return Window{Name: w.Name, Used: latest.Used, ResetsAt: latest.ResetsAt}
	default:
		w.ResetsAt = latest.ResetsAt
		w.Used = max(w.Used, latest.Used)
	}
	hist = append(hist, budget.Sample{At: now, Used: w.Used, ResetsAt: w.ResetsAt})
	// Of a run of equal readings keep only the first and the last: the lowest
	// value in any lookback stays the same, and the file stays small however
	// often the status line redraws.
	if n := len(hist); n >= 3 && sameReading(hist[n-3], hist[n-2]) && sameReading(hist[n-2], hist[n-1]) {
		hist = append(hist[:n-2], hist[n-1])
	}
	kept := hist[:0]
	for _, s := range hist {
		if now.Sub(s.At) <= historyKeep {
			kept = append(kept, s)
		}
	}
	st.Windows[w.Name] = kept
	return w
}

func sameReading(a, b budget.Sample) bool {
	return a.Used == b.Used && a.ResetsAt.Equal(b.ResetsAt)
}
