package statusline

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/syedshariq-a/claude-observability-stack/internal/budget"
)

// projectionLookback is the history the status line uses to project when a
// window runs out. Use is reported in whole percents, so shorter lookbacks
// would mostly see no change at all.
const projectionLookback = 15 * time.Minute

// alertStale is how old the cached alert state may be before it is not shown.
const alertStale = 5 * time.Minute

// Render builds the status line: model, then each window's use and time to
// reset, a projected exhaustion when the history supports one, and a marker
// when a plan alert is firing.
func Render(in Input, merged []Window, st State, now time.Time) string {
	var parts []string
	if len(st.Alerts.Firing) > 0 && now.Sub(st.Alerts.Checked) < alertStale && len(merged) > 0 {
		parts = append(parts, "⚠ "+strings.Join(st.Alerts.Firing, ","))
	}
	if in.Model != "" {
		parts = append(parts, in.Model)
	}
	if len(merged) == 0 {
		parts = append(parts, "no plan data yet")
	}
	for _, w := range merged {
		s := fmt.Sprintf("%s %d%%", w.Name, int(math.Round(w.Used*100)))
		var notes []string
		if at, ok := budget.Exhaustion(st.Windows[w.Name], now, projectionLookback); ok {
			notes = append(notes, "out in "+Duration(at.Sub(now)))
		}
		notes = append(notes, "resets in "+Duration(budget.TimeToReset(w.ResetsAt, now)))
		parts = append(parts, s+" ("+strings.Join(notes, ", ")+")")
	}
	return strings.Join(parts, " | ")
}

// Duration formats d compactly: 45m, 3h05m, 2d4h.
func Duration(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	m := int(d.Round(time.Minute) / time.Minute)
	switch {
	case m < 60:
		return fmt.Sprintf("%dm", m)
	case m < 24*60:
		return fmt.Sprintf("%dh%02dm", m/60, m%60)
	default:
		return fmt.Sprintf("%dd%dh", m/(24*60), (m%(24*60))/60)
	}
}
