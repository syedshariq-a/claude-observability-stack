package dashboards

import (
	"encoding/json"
	"regexp"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/syedshariq-a/claude-observability-stack/deploy"
)

type query struct {
	dashboard, panel, refID, uid, expr string
}

func queries(t *testing.T) []query {
	t.Helper()
	all, err := All()
	if err != nil {
		t.Fatal(err)
	}
	var out []query
	for _, d := range all {
		data, err := json.Marshal(d.Model)
		if err != nil {
			t.Fatal(err)
		}
		var m struct {
			Panels []struct {
				Title   string `json:"title"`
				Targets []struct {
					RefID      string `json:"refId"`
					Expr       string `json:"expr"`
					Datasource struct {
						UID string `json:"uid"`
					} `json:"datasource"`
				} `json:"targets"`
			} `json:"panels"`
		}
		if err := json.Unmarshal(data, &m); err != nil {
			t.Fatal(err)
		}
		for _, p := range m.Panels {
			for _, q := range p.Targets {
				out = append(out, query{d.File, p.Title, q.RefID, q.Datasource.UID, q.Expr})
			}
		}
	}
	return out
}

func TestEveryQueryIsComplete(t *testing.T) {
	qs := queries(t)
	if len(qs) < 30 {
		t.Fatalf("only %d queries", len(qs))
	}
	for _, q := range qs {
		if q.refID == "" || q.expr == "" || (q.uid != PrometheusUID && q.uid != LokiUID) {
			t.Errorf("%s %q: incomplete query %+v", q.dashboard, q.panel, q)
		}
	}
}

// Claude Code's counters are deltas (docs/adr/0003): rate() and increase()
// give wrong answers on them.
func TestDeltaCountersAreSummed(t *testing.T) {
	wrong := regexp.MustCompile(`\b(rate|irate|increase)\([^)]*claude_code_`)
	for _, q := range queries(t) {
		if wrong.MatchString(q.expr) {
			t.Errorf("%s %q uses rate or increase on a delta counter: %s", q.dashboard, q.panel, q.expr)
		}
	}
}

// TestMetricNamesAreKnown catches a misspelt metric, which would only show up
// as an empty panel.
func TestMetricNamesAreKnown(t *testing.T) {
	known := []string{
		tokens, cost, activeTime, sessions, linesOfCode, commits, editDecisions,
		"cos_plan_used_ratio", "ALERTS",
	}
	name := regexp.MustCompile(`\b(claude_code_\w+|cos_plan_\w+|ALERTS)\b`)
	rule := regexp.MustCompile(`\bcos:plan_\w+:\w+\b`)
	rules := ruleNames(t)
	for _, q := range queries(t) {
		for _, n := range name.FindAllString(q.expr, -1) {
			if !slices.Contains(known, n) {
				t.Errorf("%s %q: unknown metric %s", q.dashboard, q.panel, n)
			}
		}
		for _, r := range rule.FindAllString(q.expr, -1) {
			if !slices.Contains(rules, r) {
				t.Errorf("%s %q: no recording rule %s in deploy/rules", q.dashboard, q.panel, r)
			}
		}
	}
}

func TestUIDsAreUnique(t *testing.T) {
	all, err := All()
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, d := range all {
		uid := *d.Model.Uid
		if seen[uid] || !strings.HasPrefix(uid, "cos-") {
			t.Errorf("uid %q is repeated or lacks the cos- prefix", uid)
		}
		seen[uid] = true
	}
}

func ruleNames(t *testing.T) []string {
	t.Helper()
	data, err := deploy.Files.ReadFile("rules/plan-budget.yml")
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Groups []struct {
			Rules []struct {
				Record string `yaml:"record"`
			} `yaml:"rules"`
		} `yaml:"groups"`
	}
	if err := yaml.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, g := range doc.Groups {
		for _, r := range g.Rules {
			if r.Record != "" {
				out = append(out, r.Record)
			}
		}
	}
	return out
}
