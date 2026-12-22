package otlpsend

import (
	"encoding/json"
	"strconv"
	"time"
)

// Gauge is one gauge data point to send.
type Gauge struct {
	Name   string // OTLP name, such as cos.plan.used
	Unit   string // UCUM unit: "1" for a ratio, "s" for seconds
	Value  float64
	Labels map[string]string
	At     time.Time
}

type attr struct {
	Key   string `json:"key"`
	Value struct {
		StringValue string `json:"stringValue"`
	} `json:"value"`
}

func attrs(m map[string]string, order []string) []attr {
	out := make([]attr, 0, len(m))
	for _, k := range order {
		v, ok := m[k]
		if !ok {
			continue
		}
		a := attr{Key: k}
		a.Value.StringValue = v
		out = append(out, a)
	}
	return out
}

// GaugeRequest encodes gauges as one OTLP JSON metrics export request, with
// resource as the only resource attributes. Labels are written in the order
// given by labelOrder, and labels not named there are left out, so nothing is
// sent that the caller did not choose.
func GaugeRequest(resource map[string]string, resourceOrder []string, scope string, gauges []Gauge, labelOrder []string) ([]byte, error) {
	type point struct {
		TimeUnixNano string  `json:"timeUnixNano"`
		AsDouble     float64 `json:"asDouble"`
		Attributes   []attr  `json:"attributes"`
	}
	type metric struct {
		Name  string `json:"name"`
		Unit  string `json:"unit,omitempty"`
		Gauge struct {
			DataPoints []point `json:"dataPoints"`
		} `json:"gauge"`
	}
	var metrics []metric
	index := map[string]int{}
	for _, g := range gauges {
		i, ok := index[g.Name]
		if !ok {
			metrics = append(metrics, metric{Name: g.Name, Unit: g.Unit})
			i = len(metrics) - 1
			index[g.Name] = i
		}
		metrics[i].Gauge.DataPoints = append(metrics[i].Gauge.DataPoints, point{
			TimeUnixNano: strconv.FormatInt(g.At.UnixNano(), 10),
			AsDouble:     g.Value,
			Attributes:   attrs(g.Labels, labelOrder),
		})
	}
	req := map[string]any{
		"resourceMetrics": []any{map[string]any{
			"resource": map[string]any{"attributes": attrs(resource, resourceOrder)},
			"scopeMetrics": []any{map[string]any{
				"scope":   map[string]any{"name": scope},
				"metrics": metrics,
			}},
		}},
	}
	return json.Marshal(req)
}
