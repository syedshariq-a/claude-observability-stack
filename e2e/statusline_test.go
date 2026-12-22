//go:build e2e

package e2e

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// buildCos builds the binary once per test run.
func buildCos(t *testing.T) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "cos")
	cmd := exec.CommandContext(context.Background(), "go", "build", "-o", bin, "../cmd/cos")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	return bin
}

// runStatusline runs `cos statusline` the way Claude Code does: JSON on stdin.
func runStatusline(t *testing.T, bin string, input []byte, env ...string) string {
	t.Helper()
	cmd := exec.CommandContext(context.Background(), bin, "statusline")
	cmd.Stdin = bytes.NewReader(input)
	cmd.Env = append(os.Environ(), env...)
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("cos statusline: %v", err)
	}
	return string(out)
}

// TestStatuslineGaugesKeepOneSeriesPerWindow runs the binary 20 times, as 20
// status line redraws would, with the throttle off. Every run is a new process,
// yet Prometheus must hold exactly one series per window, with many samples.
func TestStatuslineGaugesKeepOneSeriesPerWindow(t *testing.T) {
	bin := buildCos(t)
	input, err := os.ReadFile("../testdata/recorded/statusline/after-response.json")
	if err != nil {
		t.Fatal(err)
	}
	cache := t.TempDir()
	start := time.Now()
	for range 20 {
		out := runStatusline(t, bin, input, "COS_SEND_INTERVAL=0", "COS_CACHE_DIR="+cache, "COS_TIMEOUT=2s")
		if !strings.Contains(out, "5h 43%") {
			t.Fatalf("line = %q", out)
		}
		time.Sleep(20 * time.Millisecond)
	}
	if log, err := os.ReadFile(filepath.Join(cache, "statusline.log")); err == nil {
		t.Fatalf("a run logged a problem:\n%s", log)
	}
	eventually(t, "one series per window, every sample stored", func() error {
		for _, name := range []string{"cos_plan_used_ratio", "cos_plan_resets_at_seconds", "cos_plan_observed_timestamp_seconds"} {
			v, err := pc.Query(context.Background(), fmt.Sprintf(`count by (window) (%s)`, name), time.Time{})
			if err != nil {
				return err
			}
			if len(v) != 2 {
				return fmt.Errorf("%s: windows %v", name, v)
			}
			for _, s := range v {
				if s.Value != 1 {
					return fmt.Errorf("%s{window=%q}: %v series, want 1", name, s.Labels["window"], s.Value)
				}
			}
		}
		// Evaluate at this machine's time: Docker's VM clock can differ from it.
		window := fmt.Sprintf("%ds", int(time.Since(start).Seconds())+5)
		v, err := pc.Query(context.Background(), fmt.Sprintf(`count_over_time(cos_plan_used_ratio{window="5h"}[%s])`, window), time.Now())
		if err != nil {
			return err
		}
		if len(v) != 1 || v[0].Value < 20 {
			return fmt.Errorf("samples in the last %s: %v, want at least 20", window, v)
		}
		u, err := pc.Query(context.Background(), `cos_plan_used_ratio{window="5h"}`, time.Time{})
		if err != nil {
			return err
		}
		if len(u) != 1 || u[0].Value != 0.43 {
			return fmt.Errorf("used = %v", u)
		}
		if job := u[0].Labels["job"]; job != "claude-observability-stack" {
			return fmt.Errorf("job = %q", job)
		}
		return nil
	})
}
