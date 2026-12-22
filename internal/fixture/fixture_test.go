package fixture

import (
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const rawMetrics = `{"resourceMetrics":[{"resource":{"attributes":[
 {"key":"service.name","value":{"stringValue":"claude-code"}},
 {"key":"os.version","value":{"stringValue":"25.6.0"}}]},
 "scopeMetrics":[{"metrics":[{"name":"claude_code.token.usage","unit":"tokens","sum":{"aggregationTemporality":1,"isMonotonic":true,
 "dataPoints":[{"asDouble":2,"timeUnixNano":"1","attributes":[
  {"key":"user.email","value":{"stringValue":"someone@example.com"}},
  {"key":"user.account_uuid","value":{"stringValue":"0b1c7f9e-1111-2222-3333-444455556666"}},
  {"key":"organization.id","value":{"stringValue":"0b1c7f9e-1111-2222-3333-444455556667"}},
  {"key":"session.id","value":{"stringValue":"0b1c7f9e-1111-2222-3333-444455556668"}},
  {"key":"type","value":{"stringValue":"input"}},
  {"key":"some.future.attribute","value":{"stringValue":"/Users/someone/project"}}]}]}}]}]}]}`

const rawLogs = `{"resourceLogs":[{"resource":{"attributes":[]},"scopeLogs":[{"logRecords":[
 {"body":{"stringValue":"claude_code.plugin_loaded"},"attributes":[{"key":"plugin.name","value":{"stringValue":"private-plugin"}}]},
 {"body":{"stringValue":"claude_code.user_prompt"},"attributes":[
  {"key":"session.id","value":{"stringValue":"0b1c7f9e-1111-2222-3333-444455556668"}},
  {"key":"prompt","value":{"stringValue":"<REDACTED>"}},
  {"key":"prompt_length","value":{"stringValue":"29"}},
  {"key":"message.uuid","value":{"stringValue":"0b1c7f9e-1111-2222-3333-444455556669"}}]},
 {"body":{"stringValue":"claude_code.assistant_response"},"attributes":[
  {"key":"response","value":{"stringValue":"some real answer"}}]}]}]}]}`

func TestScrubLineRemovesEverythingPersonal(t *testing.T) {
	ph := NewPlaceholders()
	for _, raw := range []string{rawMetrics, rawLogs} {
		if len(FindLeaks([]byte(raw))) == 0 {
			t.Fatal("the raw input should contain leaks, or this test proves nothing")
		}
		out, err := ScrubLine([]byte(raw), ph)
		if err != nil {
			t.Fatal(err)
		}
		if leaks := FindLeaks(out); len(leaks) > 0 {
			t.Errorf("scrubbed output still leaks: %+v\n%s", leaks, out)
		}
		for _, gone := range []string{"os.version", "some.future.attribute", "plugin_loaded", "message.uuid", "some real answer"} {
			if strings.Contains(string(out), gone) {
				t.Errorf("scrubbed output still contains %q", gone)
			}
		}
	}
}

func TestScrubLineKeepsUsageAndUsesStablePlaceholders(t *testing.T) {
	ph := NewPlaceholders()
	m, err := ScrubLine([]byte(rawMetrics), ph)
	if err != nil {
		t.Fatal(err)
	}
	l, err := ScrubLine([]byte(rawLogs), ph)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"type"`, `"service.name"`, `"asDouble":2`, `"session-1"`} {
		if !strings.Contains(string(m), want) {
			t.Errorf("metrics lost %s: %s", want, m)
		}
	}
	for _, want := range []string{`"session-1"`, `"<REDACTED>"`, `"prompt_length"`} {
		if !strings.Contains(string(l), want) {
			t.Errorf("logs lost %s: %s", want, l)
		}
	}
}

func TestFindLeaks(t *testing.T) {
	tests := map[string]string{
		"email":              `{"a":"x@example.com"}`,
		"uuid":               `{"a":"0B1C7F9E-1111-2222-3333-444455556666"}`,
		"path":               `{"cwd":"/home/someone/repo"}`,
		"windows path":       `{"cwd":"C:\\\\Users\\\\x"}`,
		"identity attribute": `{"key":"organization.id","value":{"stringValue":"x"}}`,
		"real session id":    `{"session_id":"abc123"}`,
		"otlp session id":    `{"key":"session.id","value":{"stringValue":"abc123"}}`,
		"prompt text":        `{"key":"prompt","value":{"stringValue":"fix my bug"}}`,
		"request id":         `{"request_id":"req_011CABCDEFGHIJ"}`,
	}
	for name, doc := range tests {
		if len(FindLeaks([]byte(doc))) == 0 {
			t.Errorf("%s: no leak found in %s", name, doc)
		}
	}
	clean := `{"session_id":"session-3","key":"prompt","value":{"stringValue":"<REDACTED>"}}`
	if leaks := FindLeaks([]byte(clean)); len(leaks) > 0 {
		t.Errorf("false positives: %+v", leaks)
	}
}

// TestCommittedFixturesArePrivate is the guard on everything under testdata/.
func TestCommittedFixturesArePrivate(t *testing.T) {
	root := filepath.Join("..", "..", "testdata")
	files := 0
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		files++
		for _, l := range FindLeaks(data) {
			t.Errorf("%s: %s: %q", path, l.Kind, l.Match)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if files == 0 {
		t.Fatal("no fixtures found")
	}
}

// TestRecordedFixturesSayWhereTheyCameFrom checks each recorded fixture directory
// has a meta.json naming the Claude Code version.
func TestRecordedFixturesSayWhereTheyCameFrom(t *testing.T) {
	dirs, err := filepath.Glob(filepath.Join("..", "..", "testdata", "recorded", "*"))
	if err != nil {
		t.Fatal(err)
	}
	for _, dir := range dirs {
		var meta struct {
			Recorded          bool   `json:"recorded"`
			ClaudeCodeVersion string `json:"claude_code_version"`
		}
		data, err := os.ReadFile(filepath.Join(dir, "meta.json"))
		if err != nil {
			t.Errorf("%s: %v", dir, err)
			continue
		}
		if err := json.Unmarshal(data, &meta); err != nil || !meta.Recorded || meta.ClaudeCodeVersion == "" {
			t.Errorf("%s/meta.json must say recorded: true and claude_code_version", dir)
		}
	}
}
