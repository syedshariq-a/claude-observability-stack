package doctor

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

var now = time.Date(2026, 12, 22, 15, 0, 0, 0, time.UTC)

const goodSettings = `{
  "env": {
    "CLAUDE_CODE_ENABLE_TELEMETRY": "1",
    "OTEL_METRICS_EXPORTER": "otlp",
    "OTEL_LOGS_EXPORTER": "otlp",
    "OTEL_EXPORTER_OTLP_PROTOCOL": "http/protobuf",
    "OTEL_EXPORTER_OTLP_ENDPOINT": "http://127.0.0.1:4318",
    "OTEL_EXPORTER_OTLP_METRICS_TEMPORALITY_PREFERENCE": "delta"
  },
  "statusLine": {"type": "command", "command": "/usr/local/bin/cos statusline"}
}`

// fakeProm answers instant queries from a table; unknown queries get an
// empty vector. skew moves its clock.
func fakeProm(t *testing.T, answers map[string]string, skew time.Duration) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/-/ready":
			return
		case "/api/v1/query":
		default:
			http.NotFound(w, r)
			return
		}
		q := r.FormValue("query")
		ts := float64(time.Now().Add(skew).UnixNano()) / 1e9
		switch {
		case q == "time()":
			fmt.Fprintf(w, `{"status":"success","data":{"resultType":"scalar","result":[%f,"%f"]}}`, ts, ts)
		case answers[q] != "":
			fmt.Fprintf(w, `{"status":"success","data":{"resultType":"vector","result":[{"metric":{},"value":[%f,"%s"]}]}}`, ts, answers[q])
		default:
			fmt.Fprint(w, `{"status":"success","data":{"resultType":"vector","result":[]}}`)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func up(t *testing.T) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	t.Cleanup(srv.Close)
	return srv.URL
}

func down() string { return "http://127.0.0.1:1" }

func dockerOK(_ context.Context, name string, _ ...string) ([]byte, error) {
	if name == "docker" {
		return []byte("29.1.0\n"), nil
	}
	return []byte("{}"), nil
}

// config is a healthy machine: every check passes.
func config(t *testing.T) Config {
	t.Helper()
	dir := t.TempDir()
	settings := filepath.Join(dir, "settings.json")
	write(t, settings, goodSettings)
	cache := filepath.Join(dir, "cache")
	write(t, filepath.Join(cache, "state.json"), "{}")
	p := fakeProm(t, map[string]string{
		`count(count_over_time({job=~"claude-code|claude-code-desktop"}[24h]))`: "42",
		`time() - max(cos_plan_observed_timestamp_seconds)`:                     "20",
	}, 0)
	return Config{
		SettingsPath:  settings,
		Getenv:        func(string) string { return "" },
		CacheDir:      cache,
		CollectorURL:  up(t),
		PrometheusURL: p.URL,
		LokiURL:       up(t),
		Alertmanager:  up(t),
		GrafanaURL:    up(t),
		DockerConfig:  filepath.Join(dir, "docker"),
		Now:           time.Now,
		Run:           dockerOK,
	}
}

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func byName(checks []Check) map[string]Check {
	m := map[string]Check{}
	for _, c := range checks {
		m[c.Name] = c
	}
	return m
}

func TestHealthyMachinePasses(t *testing.T) {
	checks := Run(t.Context(), config(t))
	for _, c := range checks {
		if c.Status != OK {
			t.Errorf("%s: %s %s", c.Name, c.Status, c.Detail)
		}
	}
	if Failed(checks) {
		t.Error("Failed = true")
	}
	if len(checks) != 12 {
		t.Errorf("%d checks", len(checks))
	}
}

func TestSettingsProblems(t *testing.T) {
	tests := map[string]struct {
		settings string
		env      map[string]string
		want     Status
		detail   string
	}{
		"no settings file": {"", nil, Fail, "CLAUDE_CODE_ENABLE_TELEMETRY is not 1"},
		"set in the environment instead": {"{}", map[string]string{
			"CLAUDE_CODE_ENABLE_TELEMETRY": "1", "OTEL_METRICS_EXPORTER": "otlp", "OTEL_LOGS_EXPORTER": "console,otlp",
			"OTEL_EXPORTER_OTLP_ENDPOINT": "http://127.0.0.1:4318",
		}, OK, "telemetry on"},
		"cumulative":   {strings.Replace(goodSettings, `"delta"`, `"cumulative"`, 1), nil, Fail, "temporality"},
		"grpc":         {strings.Replace(goodSettings, `"http/protobuf"`, `"grpc"`, 1), nil, Fail, "OTLP/HTTP"},
		"elsewhere":    {strings.Replace(goodSettings, "127.0.0.1:4318", "collector:4318", 1), nil, Fail, "collector:4318"},
		"prompts on":   {strings.Replace(goodSettings, `"env": {`, `"env": {"OTEL_LOG_USER_PROMPTS": "1",`, 1), nil, OK, "recorded: prompt text (OTEL_LOG_USER_PROMPTS), response text"},
		"prompts only": {strings.Replace(goodSettings, `"env": {`, `"env": {"OTEL_LOG_USER_PROMPTS": "1", "OTEL_LOG_ASSISTANT_RESPONSES": "0",`, 1), nil, OK, "recorded: prompt text (OTEL_LOG_USER_PROMPTS)\x00"},
		"tool details": {strings.Replace(goodSettings, `"env": {`, `"env": {"OTEL_LOG_TOOL_DETAILS": "1",`, 1), nil, OK, "recorded: tool details"},
		"broken":       {`{"env": `, nil, Fail, "settings.json"},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			c := config(t)
			if tc.settings == "" {
				_ = os.Remove(c.SettingsPath)
			} else {
				write(t, c.SettingsPath, tc.settings)
			}
			c.Getenv = func(k string) string { return tc.env[k] }
			got := settingsChecks(c.Defaults())[0]
			// A trailing NUL in the expectation means the detail ends there.
			if got.Status != tc.want || !strings.Contains(got.Detail+"\x00", tc.detail) {
				t.Errorf("got %s %q, want %s containing %q", got.Status, got.Detail, tc.want, tc.detail)
			}
		})
	}
}

func TestStatusLineNotCos(t *testing.T) {
	c := config(t)
	write(t, c.SettingsPath, strings.Replace(goodSettings, "/usr/local/bin/cos statusline", "~/line.sh", 1))
	got := byName(Run(t.Context(), c))["Status line setting"]
	if got.Status != Warn || got.Fix == "" {
		t.Errorf("%+v", got)
	}
}

func TestStatuslineRuns(t *testing.T) {
	c := config(t)
	c.Now = func() time.Time { return now }
	if err := os.Chtimes(filepath.Join(c.CacheDir, "state.json"), now, now.Add(-3*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if got := statuslineRuns(c.Defaults()); got.Status != OK || got.Detail != "last run 3m" {
		t.Errorf("%+v", got)
	}
	write(t, filepath.Join(c.CacheDir, "statusline.log"), "old\n2026-12-22T14:59:00Z send: connection refused\n")
	if got := statuslineRuns(c.Defaults()); got.Status != Warn || !strings.Contains(got.Detail, "connection refused") {
		t.Errorf("%+v", got)
	}
	_ = os.RemoveAll(c.CacheDir)
	if got := statuslineRuns(c.Defaults()); got.Status != Warn || got.Fix == "" {
		t.Errorf("%+v", got)
	}
}

func TestStackDown(t *testing.T) {
	c := config(t)
	c.PrometheusURL, c.LokiURL, c.Alertmanager, c.GrafanaURL, c.CollectorURL = down(), down(), down(), down(), down()
	checks := byName(Run(t.Context(), c))
	for _, n := range []string{"Collector", "Prometheus", "Loki", "Alertmanager", "Grafana"} {
		if checks[n].Status != Fail || checks[n].Fix != "Start the stack with `cos stack up`." {
			t.Errorf("%s: %+v", n, checks[n])
		}
	}
	if checks["Claude Code telemetry"].Status != Warn {
		t.Errorf("telemetry: %+v", checks["Claude Code telemetry"])
	}
}

func TestNoData(t *testing.T) {
	c := config(t)
	c.PrometheusURL = fakeProm(t, nil, 0).URL
	checks := byName(Run(t.Context(), c))
	for _, n := range []string{"Claude Code telemetry", "Plan readings"} {
		if checks[n].Status != Warn || checks[n].Fix == "" {
			t.Errorf("%s: %+v", n, checks[n])
		}
	}
}

func TestClockSkew(t *testing.T) {
	for skew, want := range map[time.Duration]Status{17 * time.Second: OK, -45 * time.Second: Warn, 3 * time.Minute: Fail} {
		c := config(t)
		c.PrometheusURL = fakeProm(t, nil, skew).URL
		got := byName(Run(t.Context(), c))["Clock"]
		if got.Status != want {
			t.Errorf("skew %s: %+v", skew, got)
		}
	}
}

func TestDockerChecks(t *testing.T) {
	c := config(t)
	write(t, filepath.Join(c.DockerConfig, "config.json"), `{"credsStore": "desktop"}`)
	// The helper never answers, as Docker Desktop's does when it is not running.
	c.Run = func(ctx context.Context, name string, args ...string) ([]byte, error) {
		if name == "docker-credential-desktop" {
			<-ctx.Done()
			return nil, ctx.Err()
		}
		return dockerOK(ctx, name, args...)
	}
	start := time.Now()
	got := byName(dockerChecks(t.Context(), c.Defaults()))
	if h := got["Docker credential helper"]; h.Status != Warn || !strings.Contains(h.Detail, "pulls will hang") {
		t.Errorf("%+v", h)
	}
	if time.Since(start) > 7*time.Second {
		t.Error("the helper check must give up after 5 s")
	}

	c.Run = func(context.Context, string, ...string) ([]byte, error) {
		return []byte("Cannot connect to the Docker daemon"), errors.New("exit status 1")
	}
	if d := byName(dockerChecks(t.Context(), c.Defaults()))["Docker"]; d.Status != Fail || !strings.Contains(d.Detail, "Cannot connect") {
		t.Errorf("%+v", d)
	}
}
