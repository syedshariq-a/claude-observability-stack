package statusline

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/syedshariq-a/claude-observability-stack/internal/budget"
	"github.com/syedshariq-a/claude-observability-stack/internal/otlpsend"
)

// ServiceName is the OTLP service.name of everything cos sends. It is the only
// resource attribute: no host, process or instance ID, because each status line
// run is a new process, and a changing identity would make every run a new
// Prometheus series.
const ServiceName = "claude-observability-stack"

// Gauge names as sent. Prometheus stores them as cos_plan_used_ratio,
// cos_plan_resets_at_seconds and cos_plan_observed_timestamp_seconds.
const (
	GaugeUsed     = "cos.plan.used"
	GaugeResetsAt = "cos.plan.resets_at"
	GaugeObserved = "cos.plan.observed_timestamp"
)

// Payload builds the OTLP request for the merged windows. It holds only the
// window name, its use, its reset time and when it was read.
func Payload(ws []Window, now time.Time) ([]byte, error) {
	gauges := make([]otlpsend.Gauge, 0, 3*len(ws))
	for _, w := range ws {
		labels := map[string]string{"window": w.Name}
		gauges = append(gauges,
			otlpsend.Gauge{Name: GaugeUsed, Unit: "1", Value: w.Used, Labels: labels, At: now},
			otlpsend.Gauge{Name: GaugeResetsAt, Unit: "s", Value: float64(w.ResetsAt.Unix()), Labels: labels, At: now},
			otlpsend.Gauge{Name: GaugeObserved, Unit: "s", Value: float64(now.UnixMilli()) / 1000, Labels: labels, At: now},
		)
	}
	return otlpsend.GaugeRequest(
		map[string]string{"service.name": ServiceName}, []string{"service.name"},
		"github.com/syedshariq-a/claude-observability-stack", gauges, []string{"window"})
}

func send(ctx context.Context, cfg Config, ws []Window, now time.Time) error {
	body, err := Payload(ws, now)
	if err != nil {
		return err
	}
	return otlpsend.Post(ctx, cfg.HTTP, cfg.Endpoint, otlpsend.Metrics, body)
}

func sampleOf(w Window, now time.Time) budget.Sample {
	return budget.Sample{At: now, Used: w.Used, ResetsAt: w.ResetsAt}
}

// firingAlerts asks Alertmanager for active plan alerts (those with the label
// component="plan-budget"). ok is false when Alertmanager could not be asked.
func firingAlerts(ctx context.Context, cfg Config) (names []string, ok bool) {
	url := strings.TrimRight(cfg.Alertmanager, "/") +
		`/api/v2/alerts?active=true&silenced=false&inhibited=false&filter=component%3D%22plan-budget%22`
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, http.NoBody)
	if err != nil {
		return nil, false
	}
	resp, err := cfg.HTTP.Do(req)
	if err != nil {
		return nil, false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, false
	}
	var alerts []struct {
		Labels map[string]string `json:"labels"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&alerts); err != nil {
		return nil, false
	}
	for _, a := range alerts {
		if n := a.Labels["alertname"]; n != "" && !slices.Contains(names, n) {
			names = append(names, n)
		}
	}
	slices.Sort(names)
	return names, true
}
