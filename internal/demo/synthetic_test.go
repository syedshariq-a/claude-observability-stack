package demo

import (
	"encoding/json"
	"math"
	"strconv"
	"testing"
	"time"

	"github.com/syedshariq-a/claude-observability-stack/internal/otlpsend"
)

var (
	synthEnd   = time.Date(2026, 12, 22, 15, 0, 0, 0, time.UTC)
	synthStart = synthEnd.Add(-MaxBackfill)
)

func backfill(seed uint64) Recording {
	return NewSynthetic(synthStart, synthEnd, seed).Backfill(synthEnd)
}

// totals adds up token metrics and api_request event tokens, which Claude
// Code keeps equal.
func totals(rec Recording) (metricTokens, eventTokens, cost float64, names map[string]bool) {
	names = map[string]bool{}
	for _, p := range rec.Payloads {
		for _, rm := range list(p.Doc["resourceMetrics"]) {
			for _, sm := range list(obj(rm)["scopeMetrics"]) {
				for _, m := range list(obj(sm)["metrics"]) {
					name, _ := obj(m)["name"].(string)
					names[name] = true
					for _, dp := range list(obj(obj(m)["sum"])["dataPoints"]) {
						v, _ := obj(dp)["asDouble"].(json.Number).Float64()
						switch name {
						case "claude_code.token.usage":
							metricTokens += v
						case "claude_code.cost.usage":
							cost += v
						}
					}
				}
			}
		}
		for _, rl := range list(p.Doc["resourceLogs"]) {
			for _, sl := range list(obj(rl)["scopeLogs"]) {
				for _, lr := range list(obj(sl)["logRecords"]) {
					a := attrMap(obj(lr))
					names["event:"+a["event.name"]] = true
					if a["event.name"] == "api_request" {
						for _, k := range []string{"input_tokens", "output_tokens", "cache_read_tokens", "cache_creation_tokens"} {
							n, _ := strconv.Atoi(a[k])
							eventTokens += float64(n)
						}
					}
				}
			}
		}
	}
	return metricTokens, eventTokens, cost, names
}

func attrMap(rec map[string]any) map[string]string {
	out := map[string]string{}
	for _, a := range list(rec["attributes"]) {
		attr := obj(a)
		for _, v := range obj(attr["value"]) {
			out[attr["key"].(string)] = toString(v)
		}
	}
	return out
}

func toString(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case json.Number:
		return t.String()
	default:
		b, _ := json.Marshal(t)
		return string(b)
	}
}

func TestSyntheticHasEverything(t *testing.T) {
	m, e, cost, names := totals(backfill(1))
	if m == 0 || m != e {
		t.Errorf("token metrics %v, api_request events %v: must match", m, e)
	}
	if cost <= 0 {
		t.Error("no cost")
	}
	for _, want := range []string{
		"claude_code.session.count", "claude_code.token.usage", "claude_code.cost.usage",
		"claude_code.active_time.total", "claude_code.lines_of_code.count",
		"claude_code.code_edit_tool.decision", "claude_code.commit.count",
		"cos.plan.used", "cos.plan.resets_at", "cos.plan.observed_timestamp",
		"event:user_prompt", "event:api_request", "event:tool_decision", "event:tool_result",
	} {
		if !names[want] {
			t.Errorf("no %s", want)
		}
	}
}

func TestSyntheticIsRepeatable(t *testing.T) {
	a1, _, c1, _ := totals(backfill(7))
	a2, _, c2, _ := totals(backfill(7))
	b, _, _, _ := totals(backfill(8))
	if a1 != a2 || c1 != c2 {
		t.Error("the same seed must give the same data")
	}
	if a1 == b {
		t.Error("another seed should give other data")
	}
}

func TestSyntheticTimesAndDeltas(t *testing.T) {
	rec := backfill(1)
	last := map[string]int64{} // session.id + metric name -> end of the previous point
	rec.eachRecord(func(r map[string]any) {
		at := time.Unix(0, nanos(r["timeUnixNano"]))
		if at.Before(synthStart) || at.After(synthEnd) {
			t.Errorf("record at %s, outside %s..%s", at, synthStart, synthEnd)
		}
	})
	for _, p := range rec.Payloads {
		if p.Signal != otlpsend.Metrics {
			continue
		}
		for _, rm := range list(p.Doc["resourceMetrics"]) {
			for _, sm := range list(obj(rm)["scopeMetrics"]) {
				for _, m := range list(obj(sm)["metrics"]) {
					for _, dp := range list(obj(obj(m)["sum"])["dataPoints"]) {
						d := obj(dp)
						key := attrMap(d)["session.id"]
						start, end := nanos(d["startTimeUnixNano"]), nanos(d["timeUnixNano"])
						if prev, ok := last[key]; ok && start != prev && start != end-int64(time.Minute) {
							t.Errorf("delta point starts at %d; the session's previous export ended at %d", start, prev)
						}
						if end <= start {
							t.Errorf("empty interval %d..%d", start, end)
						}
						last[key] = end
					}
				}
			}
		}
	}
}

func TestSyntheticPlanReadings(t *testing.T) {
	g := NewSynthetic(synthStart, synthEnd, 1)
	var prev float64
	for _, p := range g.Backfill(synthEnd).Payloads {
		for _, rm := range list(p.Doc["resourceMetrics"]) {
			for _, sm := range list(obj(rm)["scopeMetrics"]) {
				for _, m := range list(obj(sm)["metrics"]) {
					if obj(m)["name"] != "cos.plan.used" {
						continue
					}
					for _, dp := range list(obj(obj(m)["gauge"])["dataPoints"]) {
						if attrMap(obj(dp))["window"] != "5h" {
							continue
						}
						v, _ := obj(dp)["asDouble"].(json.Number).Float64()
						if v < prev || math.Abs(v*100-math.Round(v*100)) > 1e-9 {
							t.Errorf("5h use %v after %v: must rise in whole percents", v, prev)
						}
						prev = v
					}
				}
			}
		}
	}
	if prev < 0.5 || prev > 0.6 {
		t.Errorf("5h window ends at %v, want about 0.58", prev)
	}
}
