// Package prom is a small client for the Prometheus HTTP API: instant queries
// and label values, which is all cos needs.
package prom

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// DefaultURL is the local stack's Prometheus.
const DefaultURL = "http://127.0.0.1:9090"

// Client queries one Prometheus server.
type Client struct {
	URL  string
	HTTP *http.Client
}

// Sample is one element of an instant vector.
type Sample struct {
	Labels map[string]string
	Value  float64
	Time   time.Time
}

// Vector is the result of an instant query.
type Vector []Sample

// Query runs an instant query at time at (now if zero) and returns its vector.
// Scalar results come back as a vector of one sample with no labels.
func (c Client) Query(ctx context.Context, query string, at time.Time) (Vector, error) {
	params := url.Values{"query": {query}}
	if !at.IsZero() {
		params.Set("time", strconv.FormatFloat(float64(at.UnixNano())/1e9, 'f', 3, 64))
	}
	var data struct {
		ResultType string          `json:"resultType"`
		Result     json.RawMessage `json:"result"`
	}
	if err := c.get(ctx, "/api/v1/query", params, &data); err != nil {
		return nil, err
	}
	switch data.ResultType {
	case "vector":
		var raw []struct {
			Metric map[string]string `json:"metric"`
			Value  [2]any            `json:"value"`
		}
		if err := json.Unmarshal(data.Result, &raw); err != nil {
			return nil, err
		}
		out := make(Vector, 0, len(raw))
		for _, r := range raw {
			s, err := sample(r.Value)
			if err != nil {
				return nil, err
			}
			s.Labels = r.Metric
			out = append(out, s)
		}
		return out, nil
	case "scalar":
		var raw [2]any
		if err := json.Unmarshal(data.Result, &raw); err != nil {
			return nil, err
		}
		s, err := sample(raw)
		if err != nil {
			return nil, err
		}
		s.Labels = map[string]string{}
		return Vector{s}, nil
	default:
		return nil, fmt.Errorf("unsupported result type %q", data.ResultType)
	}
}

// LabelValues lists the values of a label, such as __name__.
func (c Client) LabelValues(ctx context.Context, label string) ([]string, error) {
	var out []string
	err := c.get(ctx, "/api/v1/label/"+url.PathEscape(label)+"/values", nil, &out)
	return out, err
}

// Ready reports whether Prometheus answers its readiness endpoint.
func (c Client) Ready(ctx context.Context) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(c.URL, "/")+"/-/ready", http.NoBody)
	if err != nil {
		return err
	}
	resp, err := c.client().Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return errors.New("prometheus: " + resp.Status)
	}
	return nil
}

func (c Client) get(ctx context.Context, path string, params url.Values, into any) error {
	u := strings.TrimRight(c.URL, "/") + path
	if len(params) > 0 {
		u += "?" + params.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, http.NoBody)
	if err != nil {
		return err
	}
	resp, err := c.client().Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	var env struct {
		Status string          `json:"status"`
		Data   json.RawMessage `json:"data"`
		Error  string          `json:"error"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&env); err != nil {
		return fmt.Errorf("prometheus %s: %s: %w", path, resp.Status, err)
	}
	if env.Status != "success" {
		return fmt.Errorf("prometheus %s: %s", path, env.Error)
	}
	return json.Unmarshal(env.Data, into)
}

func (c Client) client() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return http.DefaultClient
}

func sample(v [2]any) (Sample, error) {
	ts, ok := v[0].(float64)
	if !ok {
		return Sample{}, errors.New("prometheus: bad sample time")
	}
	str, ok := v[1].(string)
	if !ok {
		return Sample{}, errors.New("prometheus: bad sample value")
	}
	f, err := strconv.ParseFloat(str, 64)
	if err != nil {
		return Sample{}, err
	}
	sec := int64(ts)
	return Sample{Value: f, Time: time.Unix(sec, int64((ts-float64(sec))*1e9))}, nil
}
