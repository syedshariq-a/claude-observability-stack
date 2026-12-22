// Package doctor checks that the pieces between Claude Code and the dashboards
// are in place, and says how to fix what is not.
package doctor

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/syedshariq-a/claude-observability-stack/internal/prom"
	"github.com/syedshariq-a/claude-observability-stack/internal/setup"
	"github.com/syedshariq-a/claude-observability-stack/internal/statusline"
)

// Status is how a check went.
type Status int

// Check outcomes, from best to worst.
const (
	OK Status = iota
	Warn
	Fail
)

func (s Status) String() string {
	return [...]string{"ok", "warn", "FAIL"}[s]
}

// Check is the outcome of one check.
type Check struct {
	Name   string
	Status Status
	Detail string
	Fix    string
}

// Config says where to look. Every field has a default for this machine.
type Config struct {
	SettingsPath  string
	Getenv        func(string) string
	CacheDir      string
	Endpoint      string // collector OTLP/HTTP endpoint Claude Code should use
	CollectorURL  string // collector health check
	PrometheusURL string
	LokiURL       string
	Alertmanager  string
	GrafanaURL    string
	DockerConfig  string // directory holding Docker's config.json
	HTTP          *http.Client
	Now           func() time.Time
	// Run runs a command with a timeout and returns its output.
	Run func(ctx context.Context, name string, args ...string) ([]byte, error)
}

// Defaults fills in what is not set.
func (c Config) Defaults() Config {
	if c.Getenv == nil {
		c.Getenv = os.Getenv
	}
	if c.CacheDir == "" {
		c.CacheDir = statusline.DefaultCacheDir()
	}
	if c.Endpoint == "" {
		c.Endpoint = "http://127.0.0.1:4318"
	}
	if c.CollectorURL == "" {
		c.CollectorURL = "http://127.0.0.1:13133"
	}
	if c.PrometheusURL == "" {
		c.PrometheusURL = prom.DefaultURL
	}
	if c.LokiURL == "" {
		c.LokiURL = "http://127.0.0.1:3100"
	}
	if c.Alertmanager == "" {
		c.Alertmanager = "http://127.0.0.1:9093"
	}
	if c.GrafanaURL == "" {
		c.GrafanaURL = "http://127.0.0.1:3000"
	}
	if c.DockerConfig == "" {
		if dir := c.Getenv("DOCKER_CONFIG"); dir != "" {
			c.DockerConfig = dir
		} else if home, err := os.UserHomeDir(); err == nil {
			c.DockerConfig = filepath.Join(home, ".docker")
		}
	}
	if c.HTTP == nil {
		c.HTTP = &http.Client{Timeout: 3 * time.Second}
	}
	if c.Now == nil {
		c.Now = time.Now
	}
	if c.Run == nil {
		c.Run = func(ctx context.Context, name string, args ...string) ([]byte, error) {
			return exec.CommandContext(ctx, name, args...).CombinedOutput()
		}
	}
	return c
}

// Run runs every check, in the order data flows.
func Run(ctx context.Context, c Config) []Check {
	c = c.Defaults()
	checks := settingsChecks(c)
	checks = append(checks, statuslineRuns(c))
	checks = append(checks, dockerChecks(ctx, c)...)
	checks = append(checks,
		service(ctx, c, "Collector", c.CollectorURL+"/"),
		service(ctx, c, "Prometheus", c.PrometheusURL+"/-/ready"),
		service(ctx, c, "Loki", c.LokiURL+"/ready"),
		service(ctx, c, "Alertmanager", c.Alertmanager+"/-/ready"),
		service(ctx, c, "Grafana", c.GrafanaURL+"/api/health"),
	)
	checks = append(checks, dataChecks(ctx, c)...)
	return checks
}

// Failed reports whether any check failed.
func Failed(checks []Check) bool {
	for _, c := range checks {
		if c.Status == Fail {
			return true
		}
	}
	return false
}

func settingsChecks(c Config) []Check {
	var settings struct {
		Env        map[string]any `json:"env"`
		StatusLine struct {
			Command string `json:"command"`
		} `json:"statusLine"`
	}
	data, err := os.ReadFile(c.SettingsPath)
	switch {
	case errors.Is(err, os.ErrNotExist):
	case err != nil:
		return []Check{{Name: "Claude Code settings", Status: Fail, Detail: err.Error()}}
	default:
		if err := json.Unmarshal(data, &settings); err != nil {
			return []Check{{Name: "Claude Code settings", Status: Fail, Detail: c.SettingsPath + ": " + err.Error()}}
		}
	}
	// A variable set in the environment Claude Code starts from wins over
	// none at all; the settings file's env wins over the environment.
	get := func(key string) string {
		if v, ok := settings.Env[key]; ok {
			return fmt.Sprint(v)
		}
		return c.Getenv(key)
	}
	fix := "Run `cos setup`, check the change, then `cos setup --apply`."
	tel := Check{Name: "Telemetry settings", Status: OK, Fix: fix}
	var problems []string
	if get("CLAUDE_CODE_ENABLE_TELEMETRY") != "1" {
		problems = append(problems, "CLAUDE_CODE_ENABLE_TELEMETRY is not 1")
	}
	for _, k := range []string{"OTEL_METRICS_EXPORTER", "OTEL_LOGS_EXPORTER"} {
		if !hasOTLP(get(k)) {
			problems = append(problems, k+" does not include otlp")
		}
	}
	if ep := get("OTEL_EXPORTER_OTLP_ENDPOINT"); ep != c.Endpoint {
		problems = append(problems, fmt.Sprintf("OTEL_EXPORTER_OTLP_ENDPOINT is %q, not %s", ep, c.Endpoint))
	}
	if p := get("OTEL_EXPORTER_OTLP_PROTOCOL"); p != "" && p != "http/protobuf" && p != "http/json" {
		problems = append(problems, fmt.Sprintf("OTEL_EXPORTER_OTLP_PROTOCOL is %q, but the endpoint is OTLP/HTTP", p))
	}
	if t := get("OTEL_EXPORTER_OTLP_METRICS_TEMPORALITY_PREFERENCE"); t != "" && t != "delta" {
		problems = append(problems, fmt.Sprintf("temporality is %q: the totals need delta (docs/adr/0003)", t))
	}
	if len(problems) > 0 {
		tel.Status, tel.Detail = Fail, strings.Join(problems, "; ")
	} else {
		tel.Detail, tel.Fix = "telemetry on, sending to "+c.Endpoint, ""
		if kept := recordedContent(get); len(kept) > 0 {
			tel.Detail += "; recorded: " + strings.Join(kept, ", ")
		}
	}

	line := Check{Name: "Status line setting", Status: OK, Detail: "runs cos statusline"}
	if !setup.IsCos(settings.StatusLine.Command) {
		line.Status, line.Fix = Warn, fix
		line.Detail = "the status line does not run cos statusline, so there are no plan readings"
	}
	return []Check{tel, line}
}

// recordedContent lists the content Claude Code's settings let into events.
// Response text follows the prompt setting unless set on its own.
func recordedContent(get func(string) string) []string {
	var kept []string
	prompts := get("OTEL_LOG_USER_PROMPTS") == "1"
	if prompts {
		kept = append(kept, "prompt text (OTEL_LOG_USER_PROMPTS)")
	}
	if r := get("OTEL_LOG_ASSISTANT_RESPONSES"); r == "1" || (r == "" && prompts) {
		kept = append(kept, "response text (OTEL_LOG_ASSISTANT_RESPONSES)")
	}
	if get("OTEL_LOG_TOOL_DETAILS") == "1" {
		kept = append(kept, "tool details such as commands and file paths (OTEL_LOG_TOOL_DETAILS)")
	}
	return kept
}

func hasOTLP(v string) bool {
	for e := range strings.SplitSeq(v, ",") {
		if strings.TrimSpace(e) == "otlp" {
			return true
		}
	}
	return false
}

// statuslineRuns looks at what the last status line runs left behind.
func statuslineRuns(c Config) Check {
	ch := Check{Name: "Status line runs"}
	info, err := os.Stat(filepath.Join(c.CacheDir, "state.json"))
	if err != nil {
		ch.Status, ch.Detail = Warn, "no status line run yet"
		ch.Fix = "Start Claude Code and send a message: the status line runs after each response."
		return ch
	}
	ch.Detail = "last run " + ago(c.Now().Sub(info.ModTime()))
	if log, err := os.ReadFile(filepath.Join(c.CacheDir, "statusline.log")); err == nil && len(log) > 0 {
		lines := strings.Split(strings.TrimSpace(string(log)), "\n")
		ch.Status = Warn
		ch.Detail += "; last problem: " + lines[len(lines)-1]
		ch.Fix = "See " + filepath.Join(c.CacheDir, "statusline.log") + ". A collector that is down is the usual cause."
	}
	return ch
}

func dockerChecks(ctx context.Context, c Config) []Check {
	d := Check{Name: "Docker", Status: OK}
	short, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	out, err := c.Run(short, "docker", "info", "--format", "{{.ServerVersion}}")
	switch {
	case short.Err() != nil:
		d.Status, d.Detail = Fail, "docker info did not answer within 5 s"
		d.Fix = "Start Docker Desktop, Colima or the Docker daemon."
	case err != nil:
		d.Status, d.Detail = Fail, firstLine(out, err)
		d.Fix = "Install Docker and start it: the stack runs in containers."
	default:
		d.Detail = "server " + strings.TrimSpace(string(out))
	}
	checks := make([]Check, 0, 2)
	checks = append(checks, d)

	// A credential helper that never answers makes every image pull hang.
	// Docker Desktop's helper does that when Docker Desktop is not running.
	var cfg struct {
		CredsStore string `json:"credsStore"`
	}
	data, err := os.ReadFile(filepath.Join(c.DockerConfig, "config.json"))
	if err != nil || json.Unmarshal(data, &cfg) != nil || cfg.CredsStore == "" {
		return checks
	}
	helper := "docker-credential-" + cfg.CredsStore
	h := Check{Name: "Docker credential helper", Status: OK, Detail: helper + " answers"}
	short2, cancel2 := context.WithTimeout(ctx, 5*time.Second)
	defer cancel2()
	out, err = c.Run(short2, helper, "list")
	switch {
	case short2.Err() != nil:
		h.Status, h.Detail = Warn, helper+" did not answer within 5 s, so image pulls will hang"
		h.Fix = "Start the app that provides it (Docker Desktop for \"desktop\"), or use a DOCKER_CONFIG without credsStore for the pulls."
	case err != nil:
		h.Status, h.Detail = Warn, helper+": "+firstLine(out, err)
		h.Fix = "Install " + helper + ", or remove credsStore from " + filepath.Join(c.DockerConfig, "config.json") + "."
	}
	return append(checks, h)
}

func service(ctx context.Context, c Config, name, url string) Check {
	ch := Check{Name: name, Status: OK, Detail: url}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, http.NoBody)
	if err == nil {
		var resp *http.Response
		if resp, err = c.HTTP.Do(req); err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				err = errors.New(resp.Status)
			}
		}
	}
	if err != nil {
		ch.Status, ch.Detail = Fail, "not ready at "+url+": "+shortErr(err)
		ch.Fix = "Start the stack with `cos stack up`."
	}
	return ch
}

func dataChecks(ctx context.Context, c Config) []Check {
	pc := prom.Client{URL: c.PrometheusURL, HTTP: c.HTTP}
	tel := Check{Name: "Claude Code telemetry", Status: OK}
	v, err := pc.Query(ctx, `count(count_over_time({job=~"claude-code|claude-code-desktop"}[24h]))`, time.Time{})
	switch {
	case err != nil:
		tel.Status, tel.Detail = Warn, "cannot ask Prometheus: "+shortErr(err)
	case len(v) == 0:
		tel.Status, tel.Detail = Warn, "no Claude Code metrics in the last 24 hours"
		tel.Fix = "Start a new Claude Code session after `cos setup --apply`: running sessions keep their old settings."
	default:
		tel.Detail = fmt.Sprintf("%.0f series in the last 24 hours", v[0].Value)
	}

	plan := Check{Name: "Plan readings", Status: OK}
	v, err = pc.Query(ctx, `time() - max(cos_plan_observed_timestamp_seconds)`, time.Time{})
	switch {
	case err != nil:
		plan.Status, plan.Detail = Warn, "cannot ask Prometheus: "+shortErr(err)
	case len(v) == 0:
		plan.Status, plan.Detail = Warn, "no plan readings in the last 5 minutes"
		plan.Fix = "Plan usage reaches the status line on a Pro, Max or Ultra plan, after the session's first response."
	default:
		plan.Detail = "last reading " + ago(time.Duration(v[0].Value*float64(time.Second)))
	}

	// The alerts compare reading times from this machine with Prometheus's
	// clock. A VM-based Docker can drift.
	clock := Check{Name: "Clock", Status: OK}
	before := c.Now()
	v, err = pc.Query(ctx, `time()`, time.Time{})
	after := c.Now()
	if err != nil || len(v) == 0 {
		clock.Status, clock.Detail = Warn, "cannot read Prometheus's clock"
	} else {
		local := before.Add(after.Sub(before) / 2)
		skew := time.Duration(v[0].Value*float64(time.Second)) - time.Duration(local.UnixNano())
		clock.Detail = fmt.Sprintf("Prometheus is %s %s", ago(time.Duration(math.Abs(float64(skew)))), map[bool]string{true: "ahead", false: "behind"}[skew > 0])
		switch abs := time.Duration(math.Abs(float64(skew))); {
		case abs > 2*time.Minute:
			clock.Status = Fail
			clock.Fix = "Readings older than 5 minutes do not count, so plan alerts may never fire. Restart the Docker VM (for Colima: colima restart)."
		case abs > 30*time.Second:
			clock.Status = Warn
			clock.Fix = "Restart the Docker VM if it grows (for Colima: colima restart)."
		}
	}
	return []Check{tel, plan, clock}
}

func ago(d time.Duration) string {
	switch {
	case d < time.Second:
		return "under a second"
	case d < time.Minute:
		return fmt.Sprintf("%d s", int(d.Seconds()))
	default:
		return statusline.Duration(d)
	}
}

func firstLine(out []byte, err error) string {
	if s := strings.TrimSpace(string(out)); s != "" {
		return strings.SplitN(s, "\n", 2)[0]
	}
	return shortErr(err)
}

func shortErr(err error) string {
	s := err.Error()
	if _, after, ok := strings.CutLast(s, ": "); ok && strings.Contains(s, "dial") {
		return after
	}
	return s
}
