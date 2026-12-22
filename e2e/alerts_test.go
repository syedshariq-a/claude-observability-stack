//go:build e2e

package e2e

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/syedshariq-a/claude-observability-stack/internal/otlpsend"
	"github.com/syedshariq-a/claude-observability-stack/internal/statusline"
)

const alertmanagerURL = "http://127.0.0.1:9093"

// TestSprintFiresFastBurnAlert sends a sprint through the collector: 16 minutes
// of readings backfilled at two points a minute, then live readings every 15
// seconds. The fast-burn alert must reach Alertmanager, and the status line must
// show it.
//
// It runs first (files sort before stack_test.go and statusline_test.go), so in
// CI no other readings share the series. The reset time is the same for every
// run within an hour, so a second local run in that hour sees no reset either;
// readings with another reset time in the last 15 minutes, from `just
// bench-statusline` for example, delay the alert until they age out. It takes
// about three minutes, most of it the alert's `for: 2m`.
func TestSprintFiresFastBurnAlert(t *testing.T) {
	now := time.Now()
	start := now.Add(-16 * time.Minute)
	reset := now.Truncate(time.Hour).Add(5 * time.Hour)
	weekReset := now.Truncate(24 * time.Hour).Add(7 * 24 * time.Hour)
	used := func(at time.Time) float64 {
		return math.Floor(30+2*at.Sub(start).Minutes()) / 100
	}
	// The weekly window rises a point every 4 minutes, so its panels have data too.
	weekUsed := func(at time.Time) float64 {
		return math.Floor(20+at.Sub(start).Minutes()/4) / 100
	}
	sendAt := func(at time.Time) {
		t.Helper()
		body, err := statusline.Payload([]statusline.Window{
			{Name: "5h", Used: used(at), ResetsAt: reset},
			{Name: "7d", Used: weekUsed(at), ResetsAt: weekReset},
		}, at)
		if err != nil {
			t.Fatal(err)
		}
		if err := otlpsend.Post(context.Background(), httpc, collector, otlpsend.Metrics, body); err != nil {
			t.Fatal(err)
		}
	}
	for at := start; at.Before(now); at = at.Add(30 * time.Second) {
		sendAt(at)
	}

	live := time.Now()
	deadline := live.Add(6 * time.Minute)
	for {
		sendAt(time.Now())
		firing, err := firingPlanAlerts()
		if err != nil {
			t.Fatal(err)
		}
		if firing["PlanBudgetFastBurn"] {
			t.Logf("PlanBudgetFastBurn fired after %s of live readings", time.Since(live).Round(time.Second))
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("PlanBudgetFastBurn did not fire within 6 minutes; firing: %v", firing)
		}
		time.Sleep(15 * time.Second)
	}

	// The slow-burn alert fires too, and Alertmanager must hide it.
	eventually(t, "PlanBudgetSlowBurn inhibited by PlanBudgetFastBurn", func() error {
		sendAt(time.Now())
		return slowBurnInhibited()
	})

	// While the alert fires, every panel of the plan budget dashboard has data.
	sendAt(time.Now())
	for _, p := range panelQueries(t, "plan-budget.json") {
		if n := p.values(t); n == 0 {
			t.Errorf("plan budget panel %q, query %s, shows no data: %s", p.Panel, p.RefID, p.Expr)
		}
	}

	input := fmt.Sprintf(`{"model":{"display_name":"Opus"},"rate_limits":{"five_hour":{"used_percentage":%g,"resets_at":%d}}}`,
		math.Round(used(time.Now())*100), reset.Unix())
	out := runStatusline(t, buildCos(t), []byte(input), "COS_CACHE_DIR="+t.TempDir(), "COS_TIMEOUT=2s")
	if !strings.HasPrefix(out, "⚠ PlanBudgetFastBurn |") {
		t.Errorf("the status line must lead with the firing alert, got %q", out)
	}
}

func slowBurnInhibited() error {
	alerts, err := getAlerts(`/api/v2/alerts?filter=alertname%3D%22PlanBudgetSlowBurn%22`)
	if err != nil {
		return err
	}
	for _, a := range alerts {
		if a.Labels["window"] != "5h" {
			continue
		}
		if a.Status.State != "suppressed" || len(a.Status.InhibitedBy) == 0 {
			return fmt.Errorf("slow-burn alert is %s, inhibited by %v", a.Status.State, a.Status.InhibitedBy)
		}
		return nil
	}
	return errors.New("no slow-burn alert yet")
}

type amAlert struct {
	Labels map[string]string `json:"labels"`
	Status struct {
		State       string   `json:"state"`
		InhibitedBy []string `json:"inhibitedBy"`
	} `json:"status"`
}

func getAlerts(path string) ([]amAlert, error) {
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, alertmanagerURL+path, http.NoBody)
	if err != nil {
		return nil, err
	}
	resp, err := httpc.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("alertmanager: %s", resp.Status)
	}
	var alerts []amAlert
	err = json.NewDecoder(resp.Body).Decode(&alerts)
	return alerts, err
}

// firingPlanAlerts returns the plan alerts Alertmanager shows: active, and
// neither silenced nor inhibited.
func firingPlanAlerts() (map[string]bool, error) {
	alerts, err := getAlerts(`/api/v2/alerts?active=true&silenced=false&inhibited=false&filter=component%3D%22plan-budget%22`)
	if err != nil {
		return nil, err
	}
	out := map[string]bool{}
	for _, a := range alerts {
		if a.Labels["window"] == "5h" {
			out[a.Labels["alertname"]] = true
		}
	}
	return out, nil
}
