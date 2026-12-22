package demo

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"math/rand/v2"
	"net/http"
	"strconv"
	"time"

	"github.com/syedshariq-a/claude-observability-stack/internal/otlpsend"
	"github.com/syedshariq-a/claude-observability-stack/internal/statusline"
)

// MaxBackfill is how far back synthetic metrics can start: Prometheus accepts
// samples up to 2 hours older than its newest (deploy/compose/prometheus).
const MaxBackfill = 115 * time.Minute

// Synthetic generates made-up Claude Code telemetry with the shape of the
// recorded fixtures: a few sessions of prompts, API requests, tool calls,
// edits and commits, exported every minute as deltas, plus the plan readings
// the status line would send. The same seed gives the same data.
type Synthetic struct {
	rng      *rand.Rand
	start    time.Time
	sessions []*session
	// cost so far, which drives the plan readings.
	cost, finalCost  float64
	reset5h, reset7d time.Time
}

type session struct {
	id         string
	from, to   time.Time // to is zero for a session that never ends
	model      string
	effort     string
	terminal   string
	seq        int
	lastExport time.Time
	started    bool
}

// models lists the models synthetic sessions use, with made-up prices in USD
// per million input, output, cache read and cache write tokens.
var models = map[string][4]float64{
	"claude-opus-5-6":   {5, 25, 0.5, 6.25},
	"claude-sonnet-5-6": {3, 15, 0.3, 3.75},
	"claude-haiku-5-5":  {1, 5, 0.1, 1.25},
}

// NewSynthetic plans sessions from start to end. The last one carries on past
// end, for live mode.
func NewSynthetic(start, end time.Time, seed uint64) *Synthetic {
	g := &Synthetic{
		rng:     rand.New(rand.NewPCG(seed, seed^0x9e3779b97f4a7c15)), //nolint:gosec // demo data, not security
		start:   start.Truncate(time.Minute),
		reset5h: end.Add(2*time.Hour + 40*time.Minute).Truncate(time.Minute),
		reset7d: end.Add(3*24*time.Hour + 5*time.Hour).Truncate(time.Hour),
	}
	span := end.Sub(g.start)
	plan := []struct {
		from, to float64 // fractions of span
		model    string
		effort   string
		terminal string
	}{
		{0, 0.22, "claude-sonnet-5-6", "medium", "vscode"},
		{0.17, 0.48, "claude-opus-5-6", "high", "iTerm.app"},
		{0.52, 0.81, "claude-opus-5-6", "medium", "vscode"},
		{0.86, -1, "claude-opus-5-6", "high", "iTerm.app"},
	}
	for _, p := range plan {
		s := &session{
			id:       g.uuid(),
			from:     g.start.Add(time.Duration(p.from * float64(span))).Truncate(time.Minute),
			model:    p.model,
			effort:   p.effort,
			terminal: p.terminal,
		}
		if p.to >= 0 {
			s.to = g.start.Add(time.Duration(p.to * float64(span))).Truncate(time.Minute)
		}
		g.sessions = append(g.sessions, s)
	}
	// The plan readings rise with cost; a dry run finds the cost at end so
	// the 5-hour window reaches about 58% then.
	dry := *g
	dry.rng = rand.New(rand.NewPCG(seed, seed^0x9e3779b97f4a7c15)) //nolint:gosec // as above
	dry.sessions = nil
	for _, s := range g.sessions {
		c := *s
		dry.sessions = append(dry.sessions, &c)
	}
	_ = dry.uuids(len(plan))
	for t := g.start.Add(time.Minute); !t.After(end); t = t.Add(time.Minute) {
		dry.Minute(t)
	}
	g.finalCost = max(dry.cost, 0.01)
	return g
}

// Minute returns the exports for the minute ending at t: Claude Code's
// metrics and events, and the plan readings at t.
func (g *Synthetic) Minute(t time.Time) []Payload {
	var out []Payload
	for _, s := range g.sessions {
		if t.Before(s.from.Add(time.Minute)) || (!s.to.IsZero() && t.After(s.to)) {
			continue
		}
		m, l := g.sessionMinute(s, t)
		out = append(out, Payload{Signal: otlpsend.Metrics, Doc: normalize(m)})
		if l != nil {
			out = append(out, Payload{Signal: otlpsend.Logs, Doc: normalize(l)})
		}
	}
	if len(out) > 0 {
		out = append(out, g.reading(t))
	}
	return out
}

// Reading returns the plan readings at t without new activity, as the status
// line sends when it redraws.
func (g *Synthetic) Reading(t time.Time) Payload { return g.reading(t) }

func (g *Synthetic) reading(t time.Time) Payload {
	frac := g.cost / g.finalCost
	ws := []statusline.Window{
		{Name: "5h", Used: whole(0.04 + 0.54*frac), ResetsAt: g.reset5h},
		{Name: "7d", Used: whole(0.31 + 0.07*frac), ResetsAt: g.reset7d},
	}
	body, _ := statusline.Payload(ws, t) //nolint:errcheck // gauges always encode
	return Payload{Signal: otlpsend.Metrics, Doc: decode(body)}
}

func whole(v float64) float64 { return math.Min(1, math.Floor(v*100)/100) }

// usage is what one minute of a session added up to, keyed by label values.
type usage struct {
	tokens map[[4]string]float64 // model, type, query_source, effort
	cost   map[[3]string]float64 // model, query_source, effort
	lines  map[string]float64    // added, removed
	edits  map[[4]string]float64 // decision, tool_name, language, source
	active map[string]float64    // cli, user
	commit float64
}

func (g *Synthetic) sessionMinute(s *session, t time.Time) (metrics, logs map[string]any) {
	u := usage{
		tokens: map[[4]string]float64{}, cost: map[[3]string]float64{}, lines: map[string]float64{},
		edits: map[[4]string]float64{}, active: map[string]float64{},
	}
	var events []map[string]any
	from := t.Add(-time.Minute)
	if g.rng.Float64() < 0.45 {
		at := from.Add(time.Duration(g.rng.IntN(20)) * time.Second)
		promptID := g.uuid()
		events = append(events, g.event(s, at, "user_prompt",
			str("prompt.id", promptID), intv("prompt_length", 20+g.rng.IntN(600))))
		u.active["user"] += float64(5 + g.rng.IntN(40))
		for range 1 + g.rng.IntN(4) {
			at = at.Add(time.Duration(1+g.rng.IntN(6)) * time.Second)
			events = append(events, g.apiRequest(s, at, s.model, "repl_main_thread", &u))
			for range g.rng.IntN(3) {
				at = at.Add(time.Duration(1+g.rng.IntN(4)) * time.Second)
				events = append(events, g.tool(s, at, &u)...)
			}
		}
		if g.rng.Float64() < 0.5 {
			events = append(events, g.apiRequest(s, at.Add(time.Second), "claude-haiku-5-5", "prompt_suggestion", &u))
		}
	}

	var points []map[string]any
	start := s.lastExport
	if start.IsZero() {
		start = from
	}
	s.lastExport = t
	common := []map[string]any{str("session.id", s.id), str("terminal.type", s.terminal)}
	dp := func(v float64, attrs ...map[string]any) map[string]any {
		return map[string]any{
			"attributes":        append(append([]map[string]any{}, common...), attrs...),
			"startTimeUnixNano": nanosOf(start), "timeUnixNano": nanosOf(t), "asDouble": v,
		}
	}
	sum := func(name, unit string, dps []map[string]any) {
		if len(dps) == 0 {
			return
		}
		points = append(points, map[string]any{
			"name": name, "unit": unit,
			"sum": map[string]any{"aggregationTemporality": 1, "isMonotonic": true, "dataPoints": dps},
		})
	}
	if !s.started {
		s.started = true
		sum("claude_code.session.count", "", []map[string]any{dp(1, str("start_type", "fresh"))})
	}
	dps := make([]map[string]any, 0, len(u.tokens))
	for k, v := range u.tokens {
		dps = append(dps, dp(v, str("model", k[0]), str("type", k[1]), str("query_source", k[2]), str("effort", k[3])))
	}
	sum("claude_code.token.usage", "tokens", dps)
	dps = make([]map[string]any, 0, len(u.cost))
	for k, v := range u.cost {
		dps = append(dps, dp(v, str("model", k[0]), str("query_source", k[1]), str("effort", k[2])))
	}
	sum("claude_code.cost.usage", "USD", dps)
	dps = make([]map[string]any, 0, len(u.active))
	for k, v := range u.active {
		dps = append(dps, dp(v, str("type", k)))
	}
	sum("claude_code.active_time.total", "s", dps)
	dps = make([]map[string]any, 0, len(u.lines))
	for k, v := range u.lines {
		dps = append(dps, dp(v, str("type", k), str("model", s.model)))
	}
	sum("claude_code.lines_of_code.count", "", dps)
	dps = make([]map[string]any, 0, len(u.edits))
	for k, v := range u.edits {
		dps = append(dps, dp(v, str("decision", k[0]), str("tool_name", k[1]), str("language", k[2]), str("source", k[3]), str("model", s.model)))
	}
	sum("claude_code.code_edit_tool.decision", "", dps)
	if u.commit > 0 {
		sum("claude_code.commit.count", "", []map[string]any{dp(u.commit)})
	}
	metrics = map[string]any{"resourceMetrics": []any{map[string]any{
		"resource": map[string]any{"attributes": resource()},
		"scopeMetrics": []any{map[string]any{
			"scope":   map[string]any{"name": "com.anthropic.claude_code", "version": claudeCodeVersion},
			"metrics": points,
		}},
	}}}
	if len(events) == 0 {
		return metrics, nil
	}
	logs = map[string]any{"resourceLogs": []any{map[string]any{
		"resource": map[string]any{"attributes": resource()},
		"scopeLogs": []any{map[string]any{
			"scope":      map[string]any{"name": "com.anthropic.claude_code.events", "version": claudeCodeVersion},
			"logRecords": events,
		}},
	}}}
	return metrics, logs
}

// claudeCodeVersion is the version the synthetic data claims to come from.
const claudeCodeVersion = "2.1.354"

func resource() []map[string]any {
	return []map[string]any{
		str("host.arch", "arm64"), str("os.type", "darwin"),
		str("service.name", "claude-code"), str("service.version", claudeCodeVersion),
	}
}

func (g *Synthetic) apiRequest(s *session, at time.Time, model, source string, u *usage) map[string]any {
	main := source == "repl_main_thread"
	in := float64(20 + g.rng.IntN(400))
	out := float64(150 + g.rng.IntN(3000))
	read := float64(15000 + g.rng.IntN(120000))
	write := float64(300 + g.rng.IntN(9000))
	effort := s.effort
	if !main {
		out, read, write, effort = float64(20+g.rng.IntN(80)), float64(2000+g.rng.IntN(6000)), 0, "none"
	}
	p := models[model]
	cost := (in*p[0] + out*p[1] + read*p[2] + write*p[3]) / 1e6
	for typ, v := range map[string]float64{"input": in, "output": out, "cacheRead": read, "cacheCreation": write} {
		if v > 0 {
			u.tokens[[4]string{model, typ, source, effort}] += v
		}
	}
	u.cost[[3]string{model, source, effort}] += cost
	g.cost += cost
	duration := 800 + g.rng.IntN(4000) + int(out*4)
	u.active["cli"] += float64(duration) / 1000
	return g.event(s, at, "api_request",
		str("model", model), str("query_source", source), str("effort", effort), str("speed", "normal"),
		intv("input_tokens", int(in)), intv("output_tokens", int(out)),
		intv("cache_read_tokens", int(read)), intv("cache_creation_tokens", int(write)),
		dbl("cost_usd", cost), intv("duration_ms", duration), intv("ttft_ms", 300+g.rng.IntN(1800)))
}

var tools = []struct {
	name   string
	weight int
}{{"Read", 30}, {"Edit", 22}, {"Bash", 20}, {"Grep", 14}, {"Write", 6}, {"Glob", 8}}

var languages = []string{"Go", "Go", "Go", "Markdown", "YAML", "TypeScript"}

func (g *Synthetic) tool(s *session, at time.Time, u *usage) []map[string]any {
	n := g.rng.IntN(100)
	name := tools[0].name
	for _, t := range tools {
		if n < t.weight {
			name = t.name
			break
		}
		n -= t.weight
	}
	decision, source := "accept", "config"
	if name == "Edit" || name == "Write" || name == "Bash" {
		source = "user_temporary"
		if g.rng.Float64() < 0.08 {
			decision, source = "reject", "user_reject"
		}
	}
	events := make([]map[string]any, 0, 2)
	events = append(events, g.event(s, at, "tool_decision",
		str("tool_name", name), str("decision", decision), str("source", source)))
	if name == "Edit" || name == "Write" {
		lang := languages[g.rng.IntN(len(languages))]
		u.edits[[4]string{decision, name, lang, source}]++
	}
	if decision == "reject" {
		return events
	}
	ok := g.rng.Float64() > 0.06
	attrs := []map[string]any{
		str("tool_name", name), str("success", strconv.FormatBool(ok)),
		intv("duration_ms", 5+g.rng.IntN(map[bool]int{true: 9000, false: 400}[name == "Bash"])),
	}
	if name == "Bash" && !ok {
		attrs = append(attrs, str("error_type", "ShellError"))
	}
	if ok && (name == "Edit" || name == "Write") {
		u.lines["added"] += float64(1 + g.rng.IntN(60))
		u.lines["removed"] += float64(g.rng.IntN(25))
	}
	if ok && name == "Bash" && g.rng.Float64() < 0.12 {
		u.commit++
	}
	return append(events, g.event(s, at.Add(time.Duration(200+g.rng.IntN(2000))*time.Millisecond), "tool_result", attrs...))
}

func (g *Synthetic) event(s *session, at time.Time, name string, attrs ...map[string]any) map[string]any {
	s.seq++
	all := make([]map[string]any, 0, 5+len(attrs))
	all = append(all,
		str("event.name", name), intv("event.sequence", s.seq),
		str("event.timestamp", at.UTC().Format("2006-01-02T15:04:05.000Z")),
		str("session.id", s.id), str("terminal.type", s.terminal))
	return map[string]any{
		"timeUnixNano": nanosOf(at), "observedTimeUnixNano": nanosOf(at),
		"body":       map[string]any{"stringValue": "claude_code." + name},
		"attributes": append(all, attrs...),
	}
}

func (g *Synthetic) uuid() string {
	a, b := g.rng.Uint64(), g.rng.Uint64()
	return fmt.Sprintf("%08x-%04x-4%03x-%04x-%012x", a>>32, (a>>16)&0xffff, a&0xfff, (b>>48)&0x3fff|0x8000, b&0xffffffffffff)
}

func (g *Synthetic) uuids(n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = g.uuid()
	}
	return out
}

func str(k, v string) map[string]any {
	return map[string]any{"key": k, "value": map[string]any{"stringValue": v}}
}

func intv(k string, v int) map[string]any {
	return map[string]any{"key": k, "value": map[string]any{"intValue": strconv.Itoa(v)}}
}

func dbl(k string, v float64) map[string]any {
	return map[string]any{"key": k, "value": map[string]any{"doubleValue": v}}
}

func nanosOf(t time.Time) string { return strconv.FormatInt(t.UnixNano(), 10) }

// Backfill generates the minutes from start to end and returns them as one
// recording, oldest first.
func (g *Synthetic) Backfill(end time.Time) Recording {
	rec := Recording{Name: "synthetic"}
	for t := g.start.Add(time.Minute); !t.After(end); t = t.Add(time.Minute) {
		rec.Payloads = append(rec.Payloads, g.Minute(t)...)
	}
	return rec
}

// Live sends a minute of activity every minute and a plan reading every 15
// seconds, as Claude Code and its status line would, until ctx ends. Each
// minute's exports go to sent.
func (g *Synthetic) Live(ctx context.Context, client *http.Client, endpoint string, from time.Time, sent func(t time.Time, n int)) error {
	tick := time.NewTicker(15 * time.Second)
	defer tick.Stop()
	next := from.Truncate(time.Minute).Add(time.Minute)
	for {
		select {
		case <-ctx.Done():
			return nil
		case now := <-tick.C:
			payloads := []Payload{g.Reading(now)}
			if !now.Before(next) {
				payloads = g.Minute(now)
				if len(payloads) == 0 {
					payloads = []Payload{g.Reading(now)}
				}
				next = next.Add(time.Minute)
				if sent != nil {
					sent(now, len(payloads))
				}
			}
			if err := (Recording{Name: "live", Payloads: payloads}).Send(ctx, client, endpoint); err != nil {
				if ctx.Err() != nil {
					return nil
				}
				return err
			}
		}
	}
}

func decode(b []byte) map[string]any {
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	var doc map[string]any
	_ = dec.Decode(&doc)
	return doc
}

// normalize makes a document's types those JSON decoding gives, which the
// rest of the package walks.
func normalize(doc map[string]any) map[string]any {
	b, _ := json.Marshal(doc) //nolint:errchkjson // only maps, strings and numbers
	return decode(b)
}
