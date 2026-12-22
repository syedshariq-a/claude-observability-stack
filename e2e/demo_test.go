//go:build e2e

package e2e

import (
	"context"
	"encoding/json"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/syedshariq-a/claude-observability-stack/internal/demo"
)

// TestSyntheticDemoTotalsAreExact sends 30 minutes of cos demo's made-up
// history and checks Prometheus stores exactly the tokens it sent. The plan
// readings are left out, so they cannot disturb the alert tests.
func TestSyntheticDemoTotalsAreExact(t *testing.T) {
	end := time.Now()
	g := demo.NewSynthetic(end.Add(-30*time.Minute), end, uint64(end.UnixNano()))
	all := g.Backfill(end)
	rec := demo.Recording{Name: all.Name}
	var sessions []string
	for _, p := range all.Payloads {
		if !strings.Contains(string(mustJSON(t, p.Doc)), `"claude-code"`) {
			continue
		}
		rec.Payloads = append(rec.Payloads, p)
		for _, id := range regexp.MustCompile(`"session.id","value":\{"stringValue":"([0-9a-f-]+)"`).FindAllStringSubmatch(string(mustJSON(t, p.Doc)), -1) {
			if !slices.Contains(sessions, id[1]) {
				sessions = append(sessions, id[1])
			}
		}
	}
	if len(sessions) == 0 {
		t.Fatal("no sessions in the synthetic history")
	}
	if err := rec.Send(context.Background(), httpc, collector); err != nil {
		t.Fatal(err)
	}
	want := expectedTokens(t, rec, 1)
	eventually(t, "synthetic token totals", func() error {
		got, err := tokenTotals(strings.Join(sessions, "|"))
		if err != nil {
			return err
		}
		return sameTotals(got, want)
	})
}

func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}
