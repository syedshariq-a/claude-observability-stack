package report

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/syedshariq-a/claude-observability-stack/internal/statusline"
)

// WriteJSON writes the report as indented JSON.
func (r Report) WriteJSON(w io.Writer) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(r)
}

// WriteText writes the report for a terminal.
func (r Report) WriteText(w io.Writer) error {
	var b strings.Builder
	loc := r.At.Location()
	fmt.Fprintf(&b, "Claude Code usage at %s\n", r.At.Format("Mon 2 Jan 2006 15:04"))
	for _, p := range r.Periods {
		since := "since 00:00"
		if !sameDay(p.Since, r.At) {
			since = "since " + p.Since.Format("Mon 2 Jan")
		}
		fmt.Fprintf(&b, "\n%s (%s)\n", capitalize(p.Name), since)
		if p.Tokens.Total() == 0 && p.CostUSD == 0 {
			b.WriteString("  No usage.\n")
			continue
		}
		t := p.Tokens
		tw := tabwriter.NewWriter(&b, 0, 0, 2, ' ', 0)
		fmt.Fprintf(tw, "  Tokens\t%s\tinput %s, output %s, cache read %s, cache write %s\n",
			Count(t.Total()), Count(t.Input), Count(t.Output), Count(t.CacheRead), Count(t.CacheCreation))
		if p.CacheHitRatio != nil {
			fmt.Fprintf(tw, "  Cache hits\t%s\tof input tokens\n", percent(*p.CacheHitRatio))
		}
		fmt.Fprintf(tw, "  Cost\t%s\tat API prices\n", dollars(p.CostUSD))
		for _, m := range p.Models {
			fmt.Fprintf(tw, "    %s\t%s\t%s\n", orUnknown(m.Model), Count(m.Tokens.Total()), dollars(m.CostUSD))
		}
		_ = tw.Flush()
	}

	b.WriteString("\nPlan\n")
	if len(r.Plan) == 0 {
		b.WriteString("  No plan reading in the last 5 minutes. Readings come from `cos statusline`, on Pro, Max and Ultra plans.\n")
	}
	tw := tabwriter.NewWriter(&b, 0, 0, 2, ' ', 0)
	for _, win := range r.Plan {
		name := map[string]string{"5h": "5-hour", "7d": "Weekly"}[win.Name]
		if name == "" {
			name = win.Name
		}
		resets := "reset time unknown"
		if !win.ResetsAt.IsZero() {
			if d := win.ResetsAt.Sub(r.At); d > 0 {
				resets = "resets in " + statusline.Duration(d)
			} else {
				resets = "has reset"
			}
		}
		fmt.Fprintf(tw, "  %s\t%s used\t%s\t%s\n", name, percent(win.Used), resets, pace(win, r.At, loc))
	}
	_ = tw.Flush()
	if len(r.Firing) > 0 {
		names := make([]string, 0, len(r.Firing))
		for _, a := range r.Firing {
			names = append(names, fmt.Sprintf("%s (%s)", a.Name, a.Window))
		}
		fmt.Fprintf(&b, "  Firing: %s\n", strings.Join(names, ", "))
	}
	_, err := io.WriteString(w, b.String())
	return err
}

func pace(win Window, now time.Time, loc *time.Location) string {
	switch {
	case win.AllUsed:
		return "all used"
	case win.RunsOutAt != nil:
		at := win.RunsOutAt.In(loc)
		layout := "15:04"
		if !sameDay(at, now) {
			layout = "Mon 15:04"
		}
		return fmt.Sprintf("burn %s, runs out in %s (%s)", burns(win), statusline.Duration(win.RunsOutAt.Sub(now)), at.Format(layout))
	case win.BurnShort != nil || win.BurnLong != nil:
		return fmt.Sprintf("burn %s, lasts until the reset", burns(win))
	default:
		return "pace not known yet"
	}
}

func burns(win Window) string {
	var parts []string
	if win.BurnShort != nil {
		parts = append(parts, fmt.Sprintf("%.2f short", *win.BurnShort))
	}
	if win.BurnLong != nil {
		parts = append(parts, fmt.Sprintf("%.2f long", *win.BurnLong))
	}
	return strings.Join(parts, ", ")
}

// Count formats a token count: 950, 12.3k, 4.56M.
func Count(v float64) string {
	switch {
	case v < 1000:
		return fmt.Sprintf("%.0f", v)
	case v < 1e6:
		return fmt.Sprintf("%.1fk", v/1e3)
	case v < 1e9:
		return fmt.Sprintf("%.2fM", v/1e6)
	default:
		return fmt.Sprintf("%.2fB", v/1e9)
	}
}

func percent(v float64) string { return fmt.Sprintf("%.0f%%", v*100) }

func dollars(v float64) string { return fmt.Sprintf("$%.2f", v) }

func orUnknown(s string) string {
	if s == "" {
		return "(no model)"
	}
	return s
}

func capitalize(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

func sameDay(a, b time.Time) bool {
	ay, am, ad := a.Date()
	by, bm, bd := b.Date()
	return ay == by && am == bm && ad == bd
}
