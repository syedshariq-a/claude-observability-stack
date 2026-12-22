package setup

import (
	"encoding/json"
	"os/exec"
	"strings"
	"testing"
)

var opts = Options{Endpoint: "http://127.0.0.1:4318", Command: "/usr/local/bin/cos"}

func plan(t *testing.T, settings string, o Options) Result {
	t.Helper()
	r, err := Plan([]byte(settings), o)
	if err != nil {
		t.Fatal(err)
	}
	if !json.Valid(r.Settings) {
		t.Fatalf("not valid JSON:\n%s", r.Settings)
	}
	return r
}

func decode(t *testing.T, data []byte) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func TestPlanOnEmptySettings(t *testing.T) {
	for _, in := range []string{"", "{}", "  \n"} {
		r := plan(t, in, opts)
		m := decode(t, r.Settings)
		env := m["env"].(map[string]any)
		want := map[string]string{
			"CLAUDE_CODE_ENABLE_TELEMETRY":                      "1",
			"OTEL_METRICS_EXPORTER":                             "otlp",
			"OTEL_LOGS_EXPORTER":                                "otlp",
			"OTEL_EXPORTER_OTLP_PROTOCOL":                       "http/protobuf",
			"OTEL_EXPORTER_OTLP_ENDPOINT":                       "http://127.0.0.1:4318",
			"OTEL_EXPORTER_OTLP_METRICS_TEMPORALITY_PREFERENCE": "delta",
		}
		for k, v := range want {
			if env[k] != v {
				t.Errorf("%s = %v, want %s", k, env[k], v)
			}
		}
		if len(env) != len(want) {
			t.Errorf("env has %d keys, want %d: %v", len(env), len(want), env)
		}
		line := m["statusLine"].(map[string]any)
		if line["type"] != "command" || line["command"] != "/usr/local/bin/cos statusline" {
			t.Errorf("statusLine = %v", line)
		}
		if len(r.Changes) != 7 {
			t.Errorf("changes = %q", r.Changes)
		}
	}
}

const existing = `{
  "model": "opus",
  "env": {
    "MY_VAR": "keep",
    "OTEL_METRICS_EXPORTER": "prometheus",
    "OTEL_LOGS_EXPORTER": "none"
  },
  "statusLine": {
    "type": "command",
    "command": "echo 'it''s mine' && ~/.claude/line.sh",
    "padding": 2
  },
  "permissions": {"allow": ["Bash(git status)"]}
}
`

func TestPlanKeepsWhatIsThere(t *testing.T) {
	r := plan(t, existing, opts)
	out := string(r.Settings)
	// Keys stay in their order.
	order := []string{`"model"`, `"env"`, `"MY_VAR"`, `"statusLine"`, `"padding"`, `"permissions"`}
	last := -1
	for _, k := range order {
		i := strings.Index(out, k)
		if i < last {
			t.Errorf("%s moved:\n%s", k, out)
		}
		last = i
	}
	m := decode(t, r.Settings)
	env := m["env"].(map[string]any)
	if env["MY_VAR"] != "keep" || env["OTEL_METRICS_EXPORTER"] != "prometheus,otlp" || env["OTEL_LOGS_EXPORTER"] != "otlp" {
		t.Errorf("env = %v", env)
	}
	if m["model"] != "opus" || m["permissions"] == nil {
		t.Errorf("other settings changed: %v", m)
	}
	line := m["statusLine"].(map[string]any)
	if line["padding"] != float64(2) {
		t.Errorf("padding lost: %v", line)
	}
	if _, ok := env["OTEL_LOG_USER_PROMPTS"]; ok {
		t.Error("prompt logging must stay off unless asked for")
	}
}

// The wrapped command must reach `cos statusline --wrap` exactly as it was,
// quotes and all, through the shell Claude Code runs it in.
func TestWrappedCommandSurvivesTheShell(t *testing.T) {
	r := plan(t, existing, Options{Endpoint: opts.Endpoint, Command: "printf '%s\\n'"})
	cmd := decode(t, r.Settings)["statusLine"].(map[string]any)["command"].(string)
	out, err := exec.CommandContext(t.Context(), "/bin/sh", "-c", cmd).Output()
	if err != nil {
		t.Fatal(err)
	}
	got := strings.Split(strings.TrimSuffix(string(out), "\n"), "\n")
	want := []string{"statusline", "--wrap", `echo 'it''s mine' && ~/.claude/line.sh`}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("arguments = %q, want %q", got, want)
	}
}

func TestPlanTwiceChangesNothing(t *testing.T) {
	spaced := Options{Endpoint: opts.Endpoint, Command: `'/Users/a b/bin/cos'`}
	for _, o := range []Options{opts, spaced} {
		for _, in := range []string{"", existing} {
			first := plan(t, in, o)
			second := plan(t, string(first.Settings), o)
			if second.Changed() || string(second.Settings) != string(first.Settings) {
				t.Errorf("second run changed %q", second.Changes)
			}
		}
	}
}

func TestLogPromptsOnlyWhenAsked(t *testing.T) {
	o := opts
	o.LogPrompts = true
	env := decode(t, plan(t, "", o).Settings)["env"].(map[string]any)
	if env["OTEL_LOG_USER_PROMPTS"] != "1" || env["OTEL_LOG_ASSISTANT_RESPONSES"] != "0" {
		t.Errorf("env = %v", env)
	}
	// A response setting already chosen is kept.
	env = decode(t, plan(t, `{"env": {"OTEL_LOG_ASSISTANT_RESPONSES": "1"}}`, o).Settings)["env"].(map[string]any)
	if env["OTEL_LOG_ASSISTANT_RESPONSES"] != "1" {
		t.Errorf("env = %v", env)
	}
}

func TestPlanRejectsBadSettings(t *testing.T) {
	for _, in := range []string{"[]", "{", `{"env": "x"}`, `{"statusLine": 3}`, `{} {}`} {
		if _, err := Plan([]byte(in), opts); err == nil {
			t.Errorf("%q: no error", in)
		}
	}
}

func TestIsCos(t *testing.T) {
	yes := []string{
		"cos statusline", "/opt/homebrew/bin/cos statusline --wrap 'x'", "~/go/bin/cos statusline",
		`'/Users/a b/bin/cos' statusline`, `"/Users/a b/bin/cos" statusline --wrap 'x'`,
	}
	no := []string{"", "cos", "echo cos statusline-ish", "costly statusline", "~/.claude/line.sh"}
	for _, c := range yes {
		if !IsCos(c) {
			t.Errorf("IsCos(%q) = false", c)
		}
	}
	for _, c := range no {
		if IsCos(c) {
			t.Errorf("IsCos(%q) = true", c)
		}
	}
}

func TestDiff(t *testing.T) {
	a := "{\n  \"a\": 1,\n  \"b\": 2\n}\n"
	b := "{\n  \"a\": 1,\n  \"b\": 3,\n  \"c\": 4\n}\n"
	want := "--- old\n+++ new\n {\n   \"a\": 1,\n-  \"b\": 2\n+  \"b\": 3,\n+  \"c\": 4\n }\n"
	if got := Diff("old", "new", []byte(a), []byte(b)); got != want {
		t.Errorf("diff =\n%s\nwant\n%s", got, want)
	}
	if Diff("a", "b", []byte(a), []byte(a)) != "" {
		t.Error("equal files must give an empty diff")
	}
}

func TestOtherEndpointReachesTheStatusLine(t *testing.T) {
	o := opts
	o.Endpoint = "http://collector.internal:4318"
	env := decode(t, plan(t, "", o).Settings)["env"].(map[string]any)
	if env["OTEL_EXPORTER_OTLP_ENDPOINT"] != o.Endpoint || env["COS_OTLP_ENDPOINT"] != o.Endpoint {
		t.Errorf("env = %v", env)
	}
	// Back to the default: the old value must not linger.
	back := plan(t, string(plan(t, "", o).Settings), opts)
	if env := decode(t, back.Settings)["env"].(map[string]any); env["COS_OTLP_ENDPOINT"] != opts.Endpoint {
		t.Errorf("env = %v", env)
	}
}
