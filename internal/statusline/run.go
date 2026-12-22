package statusline

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/syedshariq-a/claude-observability-stack/internal/otlpsend"
)

// Config controls one status line run. Zero values take the defaults.
type Config struct {
	Endpoint     string        // OTLP/HTTP endpoint of the collector
	Alertmanager string        // Alertmanager base URL, or "" to skip the alert marker
	Timeout      time.Duration // shared deadline for the network calls
	SendInterval time.Duration // send at most this often unless a value changed; negative: always
	CacheDir     string        // where the state and log files live
	Wrap         string        // a status line command whose output is shown before ours
	WrapTimeout  time.Duration
	Now          func() time.Time
	HTTP         *http.Client
}

// Defaults.
const (
	DefaultTimeout      = 150 * time.Millisecond
	DefaultSendInterval = 15 * time.Second
	DefaultWrapTimeout  = 5 * time.Second
	maxInput            = 1 << 20
	maxLog              = 64 << 10
)

// ConfigFromEnv reads COS_OTLP_ENDPOINT, COS_ALERTMANAGER_URL, COS_TIMEOUT,
// COS_SEND_INTERVAL and COS_CACHE_DIR. Bad values fall back to the defaults.
func ConfigFromEnv() Config {
	c := Config{
		Endpoint:     envOr("COS_OTLP_ENDPOINT", otlpsend.DefaultEndpoint),
		Alertmanager: envOr("COS_ALERTMANAGER_URL", "http://127.0.0.1:9093"),
		Timeout:      durationEnv("COS_TIMEOUT", DefaultTimeout),
		SendInterval: durationEnv("COS_SEND_INTERVAL", DefaultSendInterval),
		CacheDir:     os.Getenv("COS_CACHE_DIR"),
	}
	if c.CacheDir == "" {
		c.CacheDir = DefaultCacheDir()
	}
	return c
}

// DefaultCacheDir is $XDG_CACHE_HOME/claude-observability-stack, or
// ~/.cache/claude-observability-stack.
func DefaultCacheDir() string {
	base := os.Getenv("XDG_CACHE_HOME")
	if base == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return filepath.Join(os.TempDir(), "claude-observability-stack")
		}
		base = filepath.Join(home, ".cache")
	}
	return filepath.Join(base, "claude-observability-stack")
}

func (c *Config) fill() {
	if c.Endpoint == "" {
		c.Endpoint = otlpsend.DefaultEndpoint
	}
	if c.Timeout <= 0 {
		c.Timeout = DefaultTimeout
	}
	if c.SendInterval == 0 {
		c.SendInterval = DefaultSendInterval
	}
	if c.WrapTimeout <= 0 {
		c.WrapTimeout = DefaultWrapTimeout
	}
	if c.CacheDir == "" {
		c.CacheDir = DefaultCacheDir()
	}
	if c.Now == nil {
		c.Now = time.Now
	}
	if c.HTTP == nil {
		c.HTTP = &http.Client{}
	}
}

// Run does one status line run: read stdin, print one line, send the gauges.
// It always returns normally; problems go to the log file in the cache dir.
func Run(ctx context.Context, cfg Config, stdin io.Reader, stdout io.Writer) {
	cfg.fill()
	logf := logger(filepath.Join(cfg.CacheDir, "statusline.log"))
	data, err := io.ReadAll(io.LimitReader(stdin, maxInput))
	if err != nil {
		logf("read stdin: %v", err)
	}

	var wrapped string
	var wg sync.WaitGroup
	if cfg.Wrap != "" {
		wg.Go(func() { wrapped = runWrapped(ctx, cfg, data, logf) })
	}

	in, perr := Parse(data)
	if perr != nil {
		logf("parse status line input: %v", perr)
	}
	now := cfg.Now()
	statePath := filepath.Join(cfg.CacheDir, "state.json")
	st := LoadState(statePath)
	merged := make([]Window, 0, len(in.Windows))
	for _, w := range in.Windows {
		merged = append(merged, st.Merge(w, now))
	}

	netCtx, cancel := context.WithTimeout(ctx, cfg.Timeout)
	var sendErr error
	sent := false
	var nwg sync.WaitGroup
	if len(merged) > 0 && shouldSend(st, merged, now, cfg.SendInterval) {
		nwg.Go(func() {
			sendErr = send(netCtx, cfg, merged, now)
			sent = sendErr == nil
		})
	}
	var firing []string
	alertsOK := false
	if cfg.Alertmanager != "" && len(merged) > 0 {
		nwg.Go(func() { firing, alertsOK = firingAlerts(netCtx, cfg) })
	}
	nwg.Wait()
	cancel()

	if sendErr != nil {
		logf("send plan gauges: %v", sendErr)
	}
	if sent {
		// Only a send that worked counts for the throttle. Claude Code cancels a
		// run that is still going when the next one starts, so a run that never
		// got here must not stop the next one from sending.
		for _, w := range merged {
			st.Sent[w.Name] = sampleOf(w, now)
		}
	}
	if alertsOK {
		st.Alerts = AlertCache{Checked: now, Firing: firing}
	}
	if err := st.Save(statePath); err != nil {
		logf("save state: %v", err)
	}

	line := Render(in, merged, st, now)
	wg.Wait()
	if wrapped != "" {
		line = joinLines(wrapped, line)
	}
	fmt.Fprintln(stdout, line)
}

func shouldSend(st State, ws []Window, now time.Time, interval time.Duration) bool {
	if interval < 0 {
		return true
	}
	for _, w := range ws {
		last, ok := st.Sent[w.Name]
		if !ok || now.Sub(last.At) >= interval || last.Used != w.Used || !last.ResetsAt.Equal(w.ResetsAt) {
			return true
		}
	}
	return false
}

func runWrapped(ctx context.Context, cfg Config, stdin []byte, logf func(string, ...any)) string {
	ctx, cancel := context.WithTimeout(ctx, cfg.WrapTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/bin/sh", "-c", cfg.Wrap)
	cmd.Stdin = bytes.NewReader(stdin)
	var out bytes.Buffer
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		logf("wrapped command: %v", err)
	}
	return strings.TrimRight(out.String(), "\n")
}

func joinLines(theirs, ours string) string {
	if strings.Contains(theirs, "\n") {
		return theirs + "\n" + ours
	}
	return theirs + " │ " + ours
}

func logger(path string) func(string, ...any) {
	return func(format string, args ...any) {
		if fi, err := os.Stat(path); err == nil && fi.Size() > maxLog {
			_ = os.Truncate(path, 0)
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			return
		}
		f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
		if err != nil {
			return
		}
		defer f.Close()
		fmt.Fprintf(f, "%s %s\n", time.Now().UTC().Format(time.RFC3339), fmt.Sprintf(format, args...))
	}
}

func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func durationEnv(key string, def time.Duration) time.Duration {
	v := os.Getenv(key)
	if v == "" {
		return def
	}
	if v == "0" {
		return -1
	}
	d, err := time.ParseDuration(v)
	if err != nil {
		return def
	}
	return d
}
