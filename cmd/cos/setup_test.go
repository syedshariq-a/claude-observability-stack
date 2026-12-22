package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// runCos runs a cos command and returns its exit code and output. HOME and
// CLAUDE_CONFIG_DIR point into a temporary directory, so no test can reach
// the real Claude Code settings.
func runCos(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(home, ".claude"))
	var stdout, stderr bytes.Buffer
	code := run(context.Background(), args, &stdout, &stderr)
	return code, stdout.String(), stderr.String()
}

func TestSetupDefaultsToADryRun(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(path, []byte(`{"model": "opus"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	code, out, errOut := runCos(t, "setup", "--settings", path, "--command", "cos")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	for _, want := range []string{`+  "env": {`, `+    "command": "cos statusline"`, "Nothing written"} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
	if data, _ := os.ReadFile(path); string(data) != `{"model": "opus"}` {
		t.Errorf("a dry run changed the file: %s", data)
	}
}

func TestSetupApplyBacksUpAndWrites(t *testing.T) {
	now = func() time.Time { return time.Date(2026, 12, 22, 15, 4, 5, 0, time.UTC) }
	t.Cleanup(func() { now = time.Now })
	dir := t.TempDir()
	path := filepath.Join(dir, "settings.json")
	old := `{"statusLine": {"type": "command", "command": "~/line.sh"}}`
	if err := os.WriteFile(path, []byte(old), 0o640); err != nil {
		t.Fatal(err)
	}
	code, out, errOut := runCos(t, "setup", "--settings", path, "--command", "cos", "--apply")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	backup := path + ".cos-backup-20261222-150405"
	if data, err := os.ReadFile(backup); err != nil || string(data) != old {
		t.Errorf("backup = %q, %v", data, err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `"command": "cos statusline --wrap '~/line.sh'"`) {
		t.Errorf("settings:\n%s", data)
	}
	if info, _ := os.Stat(path); info.Mode().Perm() != 0o640 {
		t.Errorf("mode = %v, want the old file's 0640", info.Mode().Perm())
	}
	if !strings.Contains(out, "Backed up") {
		t.Errorf("output:\n%s", out)
	}

	code, out, _ = runCos(t, "setup", "--settings", path, "--command", "cos", "--apply")
	if code != 0 || !strings.Contains(out, "Nothing to change") {
		t.Errorf("second run: exit %d\n%s", code, out)
	}
	if matches, _ := filepath.Glob(path + ".cos-backup-*"); len(matches) != 1 {
		t.Errorf("a run that changes nothing must not back up again: %v", matches)
	}
}

func TestSetupCreatesMissingSettings(t *testing.T) {
	path := filepath.Join(t.TempDir(), "new", "settings.json")
	code, _, errOut := runCos(t, "setup", "--settings", path, "--command", "cos", "--apply")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("new settings file: %v, %v", info, err)
	}
}

func TestSetupRefusesBrokenSettings(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(path, []byte(`{"model": `), 0o600); err != nil {
		t.Fatal(err)
	}
	code, _, errOut := runCos(t, "setup", "--settings", path, "--apply")
	if code != 1 || !strings.Contains(errOut, "settings.json") {
		t.Errorf("exit %d: %s", code, errOut)
	}
	if data, _ := os.ReadFile(path); string(data) != `{"model": ` {
		t.Error("broken settings must be left alone")
	}
}

func TestSetupDefaultPathFollowsClaudeConfigDir(t *testing.T) {
	t.Setenv("CLAUDE_CONFIG_DIR", "/somewhere/else")
	if got := defaultSettingsPath(); got != "/somewhere/else/settings.json" {
		t.Errorf("path = %s", got)
	}
}

func TestSetupWritesThroughASymlink(t *testing.T) {
	dir := t.TempDir()
	real := filepath.Join(dir, "dotfiles", "settings.json")
	if err := os.MkdirAll(filepath.Dir(real), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(real, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "settings.json")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	if code, _, errOut := runCos(t, "setup", "--settings", link, "--command", "cos", "--apply"); code != 0 {
		t.Fatal(errOut)
	}
	if info, err := os.Lstat(link); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Fatal("the symlink was replaced")
	}
	if data, _ := os.ReadFile(real); !strings.Contains(string(data), "cos statusline") {
		t.Errorf("the target was not written: %s", data)
	}
}
