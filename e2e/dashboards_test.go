//go:build e2e

package e2e

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/syedshariq-a/claude-observability-stack/internal/demo"
)

const grafanaURL = "http://127.0.0.1:3000"

// TestDashboardsAreProvisioned checks that Grafana loaded every generated
// dashboard into the "Claude Code" folder.
func TestDashboardsAreProvisioned(t *testing.T) {
	var found []struct {
		UID    string `json:"uid"`
		Folder string `json:"folderTitle"`
	}
	if err := grafanaJSON(t, http.MethodGet, "/api/search?type=dash-db", nil, &found); err != nil {
		t.Fatal(err)
	}
	var uids []string
	for _, d := range found {
		if d.Folder == "Claude Code" {
			uids = append(uids, d.UID)
		}
	}
	for _, f := range dashboardFiles(t) {
		var d struct {
			UID string `json:"uid"`
		}
		if err := json.Unmarshal(readFile(t, f), &d); err != nil {
			t.Fatal(err)
		}
		if !slices.Contains(uids, d.UID) {
			t.Errorf("%s (uid %s) is not in Grafana's Claude Code folder; found %v", filepath.Base(f), d.UID, uids)
		}
	}
}

// TestUsageDashboardsShowData replays the recorded sessions and runs every
// query of the usage, sessions and value dashboards through Grafana, the way
// the browser does. Each must return data. The plan budget dashboard is
// checked while the sprint test's alert fires.
func TestUsageDashboardsShowData(t *testing.T) {
	if err := demo.ReplayAll(context.Background(), httpc, collector, time.Now(), nil); err != nil {
		t.Fatal(err)
	}
	for _, file := range []string{"usage.json", "sessions-and-tools.json", "value.json"} {
		queries := panelQueries(t, file)
		eventually(t, file+" shows data in every panel", func() error {
			var empty []string
			for _, p := range queries {
				if p.values(t) == 0 {
					empty = append(empty, fmt.Sprintf("%q %s", p.Panel, p.RefID))
				}
			}
			if len(empty) > 0 {
				return fmt.Errorf("no data in %s", strings.Join(empty, ", "))
			}
			return nil
		})
	}
}

// panelQuery is one query of one panel of a generated dashboard.
type panelQuery struct {
	Panel, RefID, Expr string
	Target             map[string]any
}

func panelQueries(t *testing.T, file string) []panelQuery {
	t.Helper()
	var d struct {
		Panels []struct {
			Title   string           `json:"title"`
			Targets []map[string]any `json:"targets"`
		} `json:"panels"`
	}
	if err := json.Unmarshal(readFile(t, filepath.Join("..", "deploy", "dashboards", file)), &d); err != nil {
		t.Fatal(err)
	}
	var out []panelQuery
	for _, p := range d.Panels {
		for _, q := range p.Targets {
			out = append(out, panelQuery{Panel: p.Title, RefID: q["refId"].(string), Expr: q["expr"].(string), Target: q})
		}
	}
	if len(out) == 0 {
		t.Fatalf("%s has no queries", file)
	}
	return out
}

// values runs the query through Grafana over the last 6 hours, as the
// dashboard's default time range does, and counts the values returned. A
// query Grafana or the data source rejects fails the test.
func (p panelQuery) values(t *testing.T) int {
	t.Helper()
	q := map[string]any{"intervalMs": 60000, "maxDataPoints": 360}
	maps.Copy(q, p.Target)
	body := map[string]any{"from": "now-6h", "to": "now", "queries": []any{q}}
	var resp struct {
		Results map[string]struct {
			Error  string `json:"error"`
			Frames []struct {
				Data struct {
					Values [][]any `json:"values"`
				} `json:"data"`
			} `json:"frames"`
		} `json:"results"`
	}
	if err := grafanaJSON(t, http.MethodPost, "/api/ds/query", body, &resp); err != nil {
		t.Fatalf("panel %q query %s: %v", p.Panel, p.RefID, err)
	}
	r := resp.Results[p.RefID]
	if r.Error != "" {
		t.Fatalf("panel %q query %s: %s\n%s", p.Panel, p.RefID, r.Error, p.Expr)
	}
	n := 0
	for _, f := range r.Frames {
		if v := f.Data.Values; len(v) > 0 {
			n += len(v[len(v)-1])
		}
	}
	return n
}

func dashboardFiles(t *testing.T) []string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join("..", "deploy", "dashboards", "*.json"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no dashboards: %v", err)
	}
	return files
}

func readFile(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

var (
	grafanaPasswordOnce sync.Once
	grafanaPassword     string
	grafanaPasswordErr  error
)

// grafanaJSON calls Grafana's API as admin, with the password the stack
// generated at first start.
func grafanaJSON(t *testing.T, method, path string, in, out any) error {
	t.Helper()
	grafanaPasswordOnce.Do(func() {
		cmd := exec.CommandContext(context.Background(), "docker", "compose", "-f", "../deploy/compose/compose.yaml",
			"exec", "-T", "grafana", "cat", "/var/lib/grafana/cos-admin-password")
		var pw []byte
		pw, grafanaPasswordErr = cmd.Output()
		grafanaPassword = strings.TrimSpace(string(pw))
	})
	if grafanaPasswordErr != nil {
		return fmt.Errorf("reading Grafana's admin password: %w", grafanaPasswordErr)
	}
	var body bytes.Buffer
	if in != nil {
		if err := json.NewEncoder(&body).Encode(in); err != nil {
			return err
		}
	}
	req, err := http.NewRequestWithContext(context.Background(), method, grafanaURL+path, &body)
	if err != nil {
		return err
	}
	req.SetBasicAuth("admin", grafanaPassword)
	req.Header.Set("Content-Type", "application/json")
	resp, err := httpc.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		var msg bytes.Buffer
		_, _ = msg.ReadFrom(resp.Body)
		return fmt.Errorf("grafana %s %s: %s: %s", method, path, resp.Status, msg.String())
	}
	return json.NewDecoder(resp.Body).Decode(out)
}
