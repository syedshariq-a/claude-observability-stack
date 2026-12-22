package main

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fakeCommands records the commands cos runs instead of running them.
func fakeCommands(t *testing.T, fail error) *[]string {
	t.Helper()
	var ran []string
	old := runCommand
	runCommand = func(_ context.Context, _, _ io.Writer, name string, args ...string) error {
		ran = append(ran, name+" "+strings.Join(args, " "))
		return fail
	}
	t.Cleanup(func() { runCommand = old })
	return &ran
}

func TestStackUp(t *testing.T) {
	ran := fakeCommands(t, nil)
	dir := filepath.Join(t.TempDir(), "stack")
	code, out, errOut := runCos(t, "stack", "up", "--dir", dir)
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	compose := filepath.Join(dir, "compose", "compose.yaml")
	if len(*ran) != 1 || (*ran)[0] != "docker compose -f "+compose+" up -d --build --wait" {
		t.Errorf("ran %q", *ran)
	}
	if _, err := os.Stat(compose); err != nil {
		t.Error(err)
	}
	if !strings.Contains(out, "cos stack password") || !strings.Contains(out, "cos setup") {
		t.Errorf("output:\n%s", out)
	}
}

func TestStackCommands(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "stack")
	fakeCommands(t, nil)
	if code, _, errOut := runCos(t, "stack", "up", "--dir", dir); code != 0 {
		t.Fatal(errOut)
	}
	compose := "docker compose -f " + filepath.Join(dir, "compose", "compose.yaml")
	for sub, want := range map[string]string{
		"down":     compose + " down",
		"status":   compose + " ps",
		"password": compose + " exec -T grafana cat /var/lib/grafana/cos-admin-password",
	} {
		ran := fakeCommands(t, nil)
		if code, _, errOut := runCos(t, "stack", sub, "--dir", dir); code != 0 {
			t.Errorf("%s: exit %d: %s", sub, code, errOut)
		}
		if len(*ran) != 1 || (*ran)[0] != want {
			t.Errorf("%s ran %q", sub, *ran)
		}
	}
}

func TestStackMistakes(t *testing.T) {
	ran := fakeCommands(t, nil)
	for _, args := range [][]string{{"stack"}, {"stack", "sideways"}, {"stack", "--dir"}, {"stack", "up", "extra"}} {
		if code, _, _ := runCos(t, args...); code != 2 {
			t.Errorf("%q: exit %d", args, code)
		}
	}
	if code, _, _ := runCos(t, "stack", "-h"); code != 0 {
		t.Errorf("-h: exit %d", code)
	}
	empty := t.TempDir()
	code, _, errOut := runCos(t, "stack", "status", "--dir", empty)
	if code != 1 || !strings.Contains(errOut, "cos stack up") {
		t.Errorf("status without a stack: exit %d: %s", code, errOut)
	}
	if len(*ran) != 0 {
		t.Errorf("ran %q", *ran)
	}
}

func TestStackUpFailurePointsAtDoctor(t *testing.T) {
	fakeCommands(t, errors.New("exit status 1"))
	code, _, errOut := runCos(t, "stack", "up", "--dir", filepath.Join(t.TempDir(), "s"))
	if code != 1 || !strings.Contains(errOut, "cos doctor") {
		t.Errorf("exit %d: %s", code, errOut)
	}
}
