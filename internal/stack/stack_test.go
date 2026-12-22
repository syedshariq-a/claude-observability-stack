package stack

import (
	"bytes"
	"context"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/syedshariq-a/claude-observability-stack/deploy"
)

func TestWriteCopiesEveryFile(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "stack")
	if err := Write(dir); err != nil {
		t.Fatal(err)
	}
	n := 0
	err := fs.WalkDir(deploy.Files, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		n++
		want, _ := fs.ReadFile(deploy.Files, p)
		got, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(p)))
		if err != nil || !bytes.Equal(got, want) {
			t.Errorf("%s differs: %v", p, err)
		}
		if info, _ := os.Stat(filepath.Join(dir, filepath.FromSlash(p))); info.Mode().Perm() != 0o644 {
			t.Errorf("%s mode %v", p, info.Mode().Perm())
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if n < 10 {
		t.Errorf("only %d files", n)
	}
	if _, err := os.Stat(ComposeFile(dir)); err != nil {
		t.Error(err)
	}
}

func TestWriteReplacesOldFiles(t *testing.T) {
	dir := t.TempDir()
	if err := Write(dir); err != nil {
		t.Fatal(err)
	}
	stale := filepath.Join(dir, "dashboards", "removed-in-this-version.json")
	keep := filepath.Join(dir, "notes.txt")
	for _, f := range []string{stale, keep} {
		if err := os.WriteFile(f, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := Write(dir); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(stale); !os.IsNotExist(err) {
		t.Error("a file from an older version was kept")
	}
	if _, err := os.Stat(keep); err != nil {
		t.Error("a file outside cos's directories was removed")
	}
}

func TestWriteRefusesAForeignDirectory(t *testing.T) {
	dir := t.TempDir()
	mine := filepath.Join(dir, "compose", "important.txt")
	if err := os.MkdirAll(filepath.Dir(mine), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(mine, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Write(dir); err == nil || !strings.Contains(err.Error(), "not made by cos") {
		t.Errorf("err = %v", err)
	}
	if _, err := os.Stat(mine); err != nil {
		t.Error("a directory cos did not make was changed")
	}
}

func TestDefaultDir(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", "/data")
	if got := DefaultDir(); got != "/data/claude-observability-stack" {
		t.Errorf("got %s", got)
	}
	t.Setenv("XDG_DATA_HOME", "")
	t.Setenv("HOME", "/home/me")
	if got := DefaultDir(); got != "/home/me/.local/share/claude-observability-stack" {
		t.Errorf("got %s", got)
	}
}

func TestCompose(t *testing.T) {
	var got []string
	run := func(_ context.Context, _, _ io.Writer, name string, args ...string) error {
		got = append([]string{name}, args...)
		return nil
	}
	if err := Compose(t.Context(), run, io.Discard, io.Discard, "/s", "ps"); err != nil {
		t.Fatal(err)
	}
	if strings.Join(got, " ") != "docker compose -f /s/compose/compose.yaml ps" {
		t.Errorf("ran %q", got)
	}
}
