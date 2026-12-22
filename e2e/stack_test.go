//go:build e2e

// Package e2e runs against a stack started with `just stack-up`. Each test
// gives its sessions a unique prefix, so runs do not see each other's data.
package e2e

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/syedshariq-a/claude-observability-stack/internal/demo"
	"github.com/syedshariq-a/claude-observability-stack/internal/otlpsend"
	"github.com/syedshariq-a/claude-observability-stack/internal/prom"
)

const (
	collector = otlpsend.DefaultEndpoint
	lokiURL   = "http://127.0.0.1:3100"
	tokens    = "claude_code_token_usage_tokens_total"
)

var (
	httpc = &http.Client{Timeout: 10 * time.Second}
	pc    = prom.Client{URL: prom.DefaultURL, HTTP: httpc}
	runID = strconv.FormatInt(time.Now().UnixNano(), 36)
)

func load(t *testing.T, name string) demo.Recording {
	t.Helper()
	rec, err := demo.Load(name)
	if err != nil {
		t.Fatal(err)
	}
	return rec
}

// send replays a copy of rec with every session renamed to session and the
// newest point at `at`.
func send(t *testing.T, rec demo.Recording, session string, at time.Time) {
	t.Helper()
	r := rec.Clone()
	r.ShiftTo(at)
	r.RenameSessions(func(string) string { return session })
	if err := r.Send(context.Background(), httpc, collector); err != nil {
		t.Fatal(err)
	}
}

// expectedTokens sums claude_code.token.usage by type, straight from the recording.
func expectedTokens(t *testing.T, rec demo.Recording, times float64) map[string]float64 {
	t.Helper()
	out := map[string]float64{}
	for _, p := range rec.Payloads {
		b, _ := json.Marshal(p.Doc)
		var doc struct {
			ResourceMetrics []struct {
				ScopeMetrics []struct {
					Metrics []struct {
						Name string `json:"name"`
						Sum  struct {
							DataPoints []struct {
								AsDouble   float64 `json:"asDouble"`
								Attributes []struct {
									Key   string `json:"key"`
									Value struct {
										StringValue string `json:"stringValue"`
									} `json:"value"`
								} `json:"attributes"`
							} `json:"dataPoints"`
						} `json:"sum"`
					} `json:"metrics"`
				} `json:"scopeMetrics"`
			} `json:"resourceMetrics"`
		}
		if err := json.Unmarshal(b, &doc); err != nil {
			t.Fatal(err)
		}
		for _, rm := range doc.ResourceMetrics {
			for _, sm := range rm.ScopeMetrics {
				for _, m := range sm.Metrics {
					if m.Name != "claude_code.token.usage" {
						continue
					}
					for _, dp := range m.Sum.DataPoints {
						for _, a := range dp.Attributes {
							if a.Key == "type" {
								out[a.Value.StringValue] += dp.AsDouble * times
							}
						}
					}
				}
			}
		}
	}
	if len(out) == 0 {
		t.Fatal("recording has no token usage")
	}
	return out
}

// eventually retries check until it passes or a minute has gone by.
func eventually(t *testing.T, what string, check func() error) {
	t.Helper()
	deadline := time.Now().Add(time.Minute)
	for {
		err := check()
		if err == nil {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("%s: %v", what, err)
		}
		time.Sleep(2 * time.Second)
	}
}

func tokenTotals(session string) (map[string]float64, error) {
	q := fmt.Sprintf(`sum by (type) (sum_over_time(%s{session_id=~%q}[6h]))`, tokens, session)
	v, err := pc.Query(context.Background(), q, time.Time{})
	if err != nil {
		return nil, err
	}
	out := map[string]float64{}
	for _, s := range v {
		out[s.Labels["type"]] = s.Value
	}
	return out, nil
}

func sameTotals(got, want map[string]float64) error {
	if len(got) != len(want) {
		return fmt.Errorf("got %v, want %v", got, want)
	}
	for k, w := range want {
		if math.Abs(got[k]-w) > 1e-6 {
			return fmt.Errorf("got %v, want %v", got, want)
		}
	}
	return nil
}

// TestDeltaTotalsAreExact is the evidence behind ADR 0003: Claude Code's delta
// sums, stored as they are, add up to exactly what was sent.
func TestDeltaTotalsAreExact(t *testing.T) {
	now := time.Now().Add(-time.Minute)
	single, interactive := load(t, "print-default"), load(t, "interactive")
	p := "e2e-" + runID + "-"

	send(t, single, p+"single", now)
	send(t, interactive, p+"interactive", now)
	send(t, single, p+"pair-a", now)
	send(t, single, p+"pair-b", now)
	send(t, single, p+"twice", now)
	send(t, single, p+"twice", now)

	cases := []struct {
		name, session string
		want          map[string]float64
	}{
		{"one export at exit", p + "single", expectedTokens(t, single, 1)},
		{"interactive session", p + "interactive", expectedTokens(t, interactive, 1)},
		{"two sessions, same labels and times", p + "pair-.*", expectedTokens(t, single, 2)},
		{"same export sent twice", p + "twice", expectedTokens(t, single, 1)},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			eventually(t, c.name, func() error {
				got, err := tokenTotals(c.session)
				if err != nil {
					return err
				}
				return sameTotals(got, c.want)
			})
		})
	}
}

// TestDeltaTotalsSurviveRestart restarts the collector and Prometheus between two
// exports of the same session. Set COS_E2E_RESTART=0 to skip it.
func TestDeltaTotalsSurviveRestart(t *testing.T) {
	if os.Getenv("COS_E2E_RESTART") == "0" {
		t.Skip("COS_E2E_RESTART=0")
	}
	single := load(t, "print-default")
	session := "e2e-" + runID + "-restart"
	now := time.Now().Add(-time.Minute)
	send(t, single, session, now.Add(-30*time.Second))
	eventually(t, "first export stored", func() error {
		got, err := tokenTotals(session)
		if err != nil {
			return err
		}
		return sameTotals(got, expectedTokens(t, single, 1))
	})
	cmd := exec.CommandContext(context.Background(), "docker", "compose", "-f", "../deploy/compose/compose.yaml", "restart", "collector", "prometheus")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("restart: %v\n%s", err, out)
	}
	eventually(t, "stack back", func() error {
		if err := pc.Ready(context.Background()); err != nil {
			return err
		}
		r := single.Clone()
		r.ShiftTo(now)
		r.RenameSessions(func(string) string { return session })
		return r.Send(context.Background(), httpc, collector)
	})
	eventually(t, "both exports counted", func() error {
		got, err := tokenTotals(session)
		if err != nil {
			return err
		}
		return sameTotals(got, expectedTokens(t, single, 2))
	})
}

// TestStoredNamesAndLabels checks the names Prometheus gives Claude Code's
// metrics, and that no identity label reaches storage (ADR 0004).
func TestStoredNamesAndLabels(t *testing.T) {
	session := "e2e-" + runID + "-labels"
	send(t, load(t, "tools"), session, time.Now().Add(-time.Minute))
	want := []string{
		"claude_code_session_count_total",
		tokens,
		"claude_code_cost_usage_USD_total",
		"claude_code_active_time_seconds_total",
		"claude_code_lines_of_code_count_total",
		"claude_code_commit_count_total",
		"claude_code_code_edit_tool_decision_total",
	}
	eventually(t, "metric names", func() error {
		for _, name := range want {
			v, err := pc.Query(context.Background(), fmt.Sprintf(`%s{session_id=%q}`, name, session), time.Time{})
			if err != nil {
				return err
			}
			if len(v) == 0 {
				return fmt.Errorf("no series named %s", name)
			}
			for _, s := range v {
				for l := range s.Labels {
					if strings.HasPrefix(l, "user_") || strings.HasPrefix(l, "organization_") {
						return fmt.Errorf("%s carries identity label %s", name, l)
					}
				}
				if s.Labels["job"] != "claude-code" || s.Labels["instance"] != "" {
					return fmt.Errorf("%s: job %q instance %q", name, s.Labels["job"], s.Labels["instance"])
				}
			}
		}
		return nil
	})
}

// TestEventsReachLoki checks that events arrive as log lines, with their
// attributes as structured metadata and no identity attributes.
func TestEventsReachLoki(t *testing.T) {
	session := "e2e-" + runID + "-loki"
	start := time.Now().Add(-10 * time.Minute)
	send(t, load(t, "tools"), session, time.Now().Add(-time.Minute))
	eventually(t, "events in Loki", func() error {
		q := url.Values{
			"query": {fmt.Sprintf(`{service_name="claude-code"} | session_id=%q`, session)},
			"start": {strconv.FormatInt(start.UnixNano(), 10)},
			"end":   {strconv.FormatInt(time.Now().UnixNano(), 10)},
			"limit": {"1000"},
		}
		req, err := http.NewRequestWithContext(context.Background(), http.MethodGet,
			lokiURL+"/loki/api/v1/query_range?"+q.Encode(), http.NoBody)
		if err != nil {
			return err
		}
		resp, err := httpc.Do(req)
		if err != nil {
			return err
		}
		defer resp.Body.Close()
		var body struct {
			Data struct {
				Result []struct {
					Stream map[string]string `json:"stream"`
					Values [][]any           `json:"values"`
				} `json:"result"`
			} `json:"data"`
		}
		if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
			return err
		}
		events := map[string]int{}
		for _, r := range body.Data.Result {
			for l := range r.Stream {
				if strings.HasPrefix(l, "user_") || strings.HasPrefix(l, "organization_") {
					return fmt.Errorf("identity attribute %s stored in Loki", l)
				}
			}
			events[r.Stream["event_name"]] += len(r.Values)
		}
		for _, e := range []string{"api_request", "tool_result", "tool_decision", "user_prompt"} {
			if events[e] == 0 {
				return fmt.Errorf("no %s events, got %v", e, events)
			}
		}
		return nil
	})
}
