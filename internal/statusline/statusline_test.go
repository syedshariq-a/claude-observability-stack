package statusline

import (
	"bytes"
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/syedshariq-a/claude-observability-stack/internal/budget"
	"github.com/syedshariq-a/claude-observability-stack/internal/fixture"
)

const (
	recorded  = "../../testdata/recorded/statusline/"
	synthetic = "../../testdata/synthetic/statusline/"
)

func read(t testing.TB, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// allInputs is every status line fixture, recorded and synthetic.
func allInputs(t testing.TB) map[string][]byte {
	t.Helper()
	out := map[string][]byte{"empty": nil}
	for _, dir := range []string{recorded, synthetic} {
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range entries {
			if e.Name() != "meta.json" {
				out[e.Name()] = read(t, dir+e.Name())
			}
		}
	}
	return out
}

func TestParse(t *testing.T) {
	tests := []struct {
		file    string
		model   string
		windows map[string]float64
		wantErr bool
	}{
		{recorded + "after-response.json", "Haiku 5.5", map[string]float64{"5h": 0.43, "7d": 0.60}, false},
		{recorded + "first-run.json", "Haiku 5.5", nil, false},
		{synthetic + "api-user.json", "Sonnet 5.6", nil, false},
		{synthetic + "five-hour-only.json", "Opus 5.6", map[string]float64{"5h": 0.12}, false},
		{synthetic + "null-values.json", "", nil, false},
		{synthetic + "fractional.json", "Opus 5.6", map[string]float64{"5h": 0.435, "7d": 0.6025}, false},
		{synthetic + "truncated.json", "", nil, true},
		{synthetic + "not-json.txt", "", nil, true},
	}
	for _, tt := range tests {
		t.Run(filepath.Base(tt.file), func(t *testing.T) {
			in, err := Parse(read(t, tt.file))
			if (err != nil) != tt.wantErr {
				t.Fatalf("err = %v, want error %v", err, tt.wantErr)
			}
			if in.Model != tt.model {
				t.Errorf("model = %q, want %q", in.Model, tt.model)
			}
			if len(in.Windows) != len(tt.windows) {
				t.Fatalf("windows = %+v, want %v", in.Windows, tt.windows)
			}
			for _, w := range in.Windows {
				if diff := w.Used - tt.windows[w.Name]; diff > 1e-9 || diff < -1e-9 {
					t.Errorf("%s used = %v, want %v", w.Name, w.Used, tt.windows[w.Name])
				}
			}
		})
	}
	in, _ := Parse(read(t, recorded+"after-response.json"))
	if in.Windows[0].ResetsAt.Unix() != 1797950400 {
		t.Errorf("resets_at = %v", in.Windows[0].ResetsAt.Unix())
	}
}

func FuzzParse(f *testing.F) {
	for _, b := range allInputs(f) {
		f.Add(b)
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		in, _ := Parse(data)
		for _, w := range in.Windows {
			if w.Used < 0 || w.Used > 1.5 {
				t.Errorf("used out of range: %v", w.Used)
			}
		}
		st := LoadState(filepath.Join(t.TempDir(), "none"))
		if Render(in, in.Windows, st, time.Now()) == "" {
			t.Error("empty line")
		}
	})
}

// hangingListener accepts connections and never answers.
func hangingListener(t *testing.T) string {
	t.Helper()
	ln, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	var conns []net.Conn
	var mu sync.Mutex
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			mu.Lock()
			conns = append(conns, c)
			mu.Unlock()
		}
	}()
	t.Cleanup(func() {
		ln.Close()
		mu.Lock()
		for _, c := range conns {
			c.Close()
		}
		mu.Unlock()
	})
	return "http://" + ln.Addr().String()
}

func testConfig(t *testing.T, endpoint string) Config {
	t.Helper()
	return Config{
		Endpoint:     endpoint,
		Alertmanager: endpoint,
		CacheDir:     t.TempDir(),
		SendInterval: -1,
	}
}

func runOnce(t *testing.T, cfg Config, input []byte) string {
	t.Helper()
	var out bytes.Buffer
	Run(context.Background(), cfg, bytes.NewReader(input), &out)
	return out.String()
}

// TestRunAlwaysPrintsOneLine: every fixture, including broken ones, gives a line,
// even with nothing listening for the gauges.
func TestRunAlwaysPrintsOneLine(t *testing.T) {
	for name, input := range allInputs(t) {
		t.Run(name, func(t *testing.T) {
			out := runOnce(t, testConfig(t, "http://127.0.0.1:1"), input)
			if strings.Count(out, "\n") != 1 || len(strings.TrimSpace(out)) == 0 {
				t.Errorf("want one non-empty line, got %q", out)
			}
		})
	}
}

// TestRunFinishesWithinTheTimeout: a collector (and Alertmanager) that accept
// the connection and never answer cost at most the timeout plus 20 ms.
func TestRunFinishesWithinTheTimeout(t *testing.T) {
	input := read(t, recorded+"after-response.json")
	for name, endpoint := range map[string]string{
		"hanging":  hangingListener(t),
		"refused":  "http://127.0.0.1:1",
		"no route": "http://192.0.2.1:4318",
	} {
		t.Run(name, func(t *testing.T) {
			cfg := testConfig(t, endpoint)
			cfg.Timeout = 150 * time.Millisecond
			start := time.Now()
			out := runOnce(t, cfg, input)
			if took := time.Since(start); took > cfg.Timeout+20*time.Millisecond {
				t.Errorf("took %v", took)
			}
			if !strings.Contains(out, "5h 43%") {
				t.Errorf("line = %q", out)
			}
		})
	}
}

// TestPayloadHoldsOnlyPlanUsage: the OTLP request built from a recorded input
// carries no session ID, working directory, transcript path or other path.
func TestPayloadHoldsOnlyPlanUsage(t *testing.T) {
	raw := read(t, recorded+"after-response.json")
	in, err := Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	body, err := Payload(in.Windows, time.Unix(1797950000, 0))
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := json.Unmarshal(body, &doc); err != nil {
		t.Fatal(err)
	}
	for _, banned := range []string{"session", "cwd", "transcript", "/work", "workspace", "prompt", "Haiku"} {
		if strings.Contains(string(body), banned) {
			t.Errorf("payload contains %q: %s", banned, body)
		}
	}
	if leaks := fixture.FindLeaks(body); len(leaks) > 0 {
		t.Errorf("leaks: %+v", leaks)
	}
	var keys []string
	var walk func(any)
	walk = func(v any) {
		switch x := v.(type) {
		case map[string]any:
			if k, ok := x["key"].(string); ok {
				keys = append(keys, k)
			}
			for _, e := range x {
				walk(e)
			}
		case []any:
			for _, e := range x {
				walk(e)
			}
		}
	}
	walk(doc)
	for _, k := range keys {
		if k != "service.name" && k != "window" {
			t.Errorf("unexpected attribute %q", k)
		}
	}
}

type collector struct {
	srv    *httptest.Server
	posts  atomic.Int32
	failed atomic.Bool
}

func newCollector(t *testing.T) *collector {
	c := &collector{}
	c.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v2/alerts" {
			_, _ = w.Write([]byte(`[]`))
			return
		}
		if c.failed.Load() {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		c.posts.Add(1)
	}))
	t.Cleanup(c.srv.Close)
	return c
}

func TestThrottle(t *testing.T) {
	c := newCollector(t)
	cfg := testConfig(t, c.srv.URL)
	cfg.SendInterval = 15 * time.Second
	now := time.Unix(1797949000, 0)
	cfg.Now = func() time.Time { return now }
	input := read(t, recorded+"after-response.json")

	runOnce(t, cfg, input)
	runOnce(t, cfg, input)
	if got := c.posts.Load(); got != 1 {
		t.Errorf("same values within 15 s: %d sends, want 1", got)
	}
	now = now.Add(16 * time.Second)
	runOnce(t, cfg, input)
	if got := c.posts.Load(); got != 2 {
		t.Errorf("after 16 s: %d sends, want 2", got)
	}
	runOnce(t, cfg, bytes.Replace(input, []byte(`"used_percentage": 43`), []byte(`"used_percentage": 44`), 1))
	if got := c.posts.Load(); got != 3 {
		t.Errorf("changed value: %d sends, want 3", got)
	}

	// A failed send does not count: the next run tries again.
	c.failed.Store(true)
	now = now.Add(20 * time.Second)
	runOnce(t, cfg, input)
	c.failed.Store(false)
	runOnce(t, cfg, input)
	if got := c.posts.Load(); got != 4 {
		t.Errorf("after a failed send: %d sends, want 4", got)
	}
}

func TestMerge(t *testing.T) {
	st := LoadState(filepath.Join(t.TempDir(), "s"))
	reset := time.Unix(1797950400, 0)
	now := time.Unix(1797949000, 0)
	w := func(used float64, r time.Time) Window { return Window{Name: "5h", Used: used, ResetsAt: r} }

	if got := st.Merge(w(0.43, reset), now); got.Used != 0.43 {
		t.Errorf("first = %v", got)
	}
	if got := st.Merge(w(0.40, reset), now.Add(time.Second)); got.Used != 0.43 {
		t.Errorf("an idle session's older, lower value must not lower use: %v", got)
	}
	if got := st.Merge(w(0.44, reset.Add(time.Second)), now.Add(2*time.Second)); got.Used != 0.44 || !got.ResetsAt.Equal(reset) {
		t.Errorf("a second of jitter in the reset time is the same window: %v", got)
	}
	if got := st.Merge(w(0.90, reset.Add(-5*time.Hour)), now.Add(3*time.Second)); got.Used != 0.44 {
		t.Errorf("an earlier window is stale and ignored: %v", got)
	}
	next := reset.Add(5 * time.Hour)
	if got := st.Merge(w(0.02, next), reset.Add(time.Minute)); got.Used != 0.02 || len(st.Windows["5h"]) != 1 {
		t.Errorf("a later reset starts a new window: %v, history %d", got, len(st.Windows["5h"]))
	}
}

func TestHistoryKeepsTheEndsOfEachRun(t *testing.T) {
	st := LoadState(filepath.Join(t.TempDir(), "s"))
	reset := time.Unix(1797950400, 0)
	start := reset.Add(-4 * time.Hour)
	used := []float64{0.10, 0.10, 0.10, 0.10, 0.11, 0.11, 0.11, 0.12}
	for i, u := range used {
		st.Merge(Window{Name: "5h", Used: u, ResetsAt: reset}, start.Add(time.Duration(i)*time.Minute))
	}
	got := make([]float64, 0, len(st.Windows["5h"]))
	for _, s := range st.Windows["5h"] {
		got = append(got, s.Used)
	}
	if want := []float64{0.10, 0.10, 0.11, 0.11, 0.12}; !slices.Equal(got, want) {
		t.Errorf("history = %v, want %v", got, want)
	}
	if h := st.Windows["5h"]; !h[1].At.Equal(start.Add(3 * time.Minute)) {
		t.Errorf("the last reading of a run must be kept, got %v", h[1].At)
	}
}

func TestConcurrentRunsKeepTheStateFileValid(t *testing.T) {
	c := newCollector(t)
	cfg := testConfig(t, c.srv.URL)
	input := read(t, recorded+"after-response.json")
	var wg sync.WaitGroup
	for range 20 {
		wg.Go(func() { runOnce(t, cfg, input) })
	}
	wg.Wait()
	var st State
	if err := json.Unmarshal(read(t, filepath.Join(cfg.CacheDir, "state.json")), &st); err != nil {
		t.Fatalf("state file is not valid JSON: %v", err)
	}
	if latest, ok := budget.Latest(st.Windows["5h"]); !ok || latest.Used != 0.43 {
		t.Errorf("state = %+v", st.Windows)
	}
}

func TestWrap(t *testing.T) {
	input := read(t, recorded+"after-response.json")
	tests := map[string]struct {
		cmd, want string
	}{
		"one line":     {`printf 'mine'`, "mine │ Haiku 5.5 | 5h 43%"},
		"reads stdin":  {`grep -o '"version": "[^"]*"'`, `"version": "2.1.354" │ Haiku`},
		"two lines":    {`printf 'a\nb\n'`, "a\nb\nHaiku 5.5"},
		"failing":      {`exit 3`, "Haiku 5.5 | 5h 43%"},
		"missing tool": {`no-such-command-here`, "Haiku 5.5 | 5h 43%"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			cfg := testConfig(t, "http://127.0.0.1:1")
			cfg.Wrap = tt.cmd
			if out := runOnce(t, cfg, input); !strings.HasPrefix(out, tt.want) {
				t.Errorf("got %q, want it to start with %q", out, tt.want)
			}
		})
	}
}

func TestAlertMarker(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v2/alerts" {
			if !strings.Contains(r.URL.RawQuery, "plan-budget") {
				t.Errorf("alert query does not filter on component: %s", r.URL.RawQuery)
			}
			_, _ = w.Write([]byte(`[{"labels":{"alertname":"PlanBudgetFastBurn","window":"5h"}},
				{"labels":{"alertname":"PlanBudgetFastBurn","window":"7d"}}]`))
		}
	}))
	defer srv.Close()
	cfg := testConfig(t, srv.URL)
	out := runOnce(t, cfg, read(t, recorded+"after-response.json"))
	if !strings.HasPrefix(out, "⚠ PlanBudgetFastBurn | Haiku 5.5") {
		t.Errorf("line = %q", out)
	}
	// With no plan data there is nothing to alert about on this line.
	if out := runOnce(t, cfg, read(t, recorded+"first-run.json")); strings.Contains(out, "⚠") {
		t.Errorf("line = %q", out)
	}
}

func TestRenderShowsExhaustion(t *testing.T) {
	reset := time.Unix(1797950400, 0)
	now := reset.Add(-2 * time.Hour)
	st := LoadState(filepath.Join(t.TempDir(), "s"))
	st.Windows["5h"] = []budget.Sample{
		{At: now.Add(-14 * time.Minute), Used: 0.40, ResetsAt: reset},
		{At: now, Used: 0.50, ResetsAt: reset},
	}
	line := Render(Input{Model: "Opus 5.6"}, []Window{{Name: "5h", Used: 0.5, ResetsAt: reset}}, st, now)
	if line != "Opus 5.6 | 5h 50% (out in 1h15m, resets in 2h00m)" {
		t.Errorf("line = %q", line)
	}
}

func TestDuration(t *testing.T) {
	for d, want := range map[time.Duration]string{
		-time.Minute:                    "0m",
		45 * time.Minute:                "45m",
		3*time.Hour + 5*time.Minute:     "3h05m",
		52*time.Hour + 10*time.Minute:   "2d4h",
		119*time.Second + time.Second/2: "2m",
	} {
		if got := Duration(d); got != want {
			t.Errorf("Duration(%v) = %q, want %q", d, got, want)
		}
	}
}
