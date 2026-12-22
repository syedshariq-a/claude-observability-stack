package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/syedshariq-a/claude-observability-stack/internal/otlpsend"
	"github.com/syedshariq-a/claude-observability-stack/internal/setup"
)

// now is replaced in tests.
var now = time.Now

func runSetup(_ context.Context, args []string, stdout, stderr io.Writer) error {
	fs := newFlags("setup", "Point Claude Code's telemetry at the local stack and make cos its status line.\n"+
		"Shows the change to the settings file; nothing is written without --apply.", stderr)
	path := fs.String("settings", defaultSettingsPath(), "Claude Code user settings `file`")
	apply := fs.Bool("apply", false, "write the change, after backing up the file")
	logPrompts := fs.Bool("log-prompts", false, "also record prompt text in Loki (off by default)")
	endpoint := fs.String("endpoint", otlpsend.DefaultEndpoint, "OTLP/HTTP `URL` of the collector")
	command := fs.String("command", defaultCommand(), "`command` the status line runs cos with")
	if err := parseFlags(fs, args); err != nil {
		return err
	}

	old, err := os.ReadFile(*path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	r, err := setup.Plan(old, setup.Options{Endpoint: *endpoint, Command: *command, LogPrompts: *logPrompts})
	if err != nil {
		return fmt.Errorf("%s: %w", *path, err)
	}
	if !r.Changed() {
		fmt.Fprintf(stdout, "%s already sends telemetry to the stack and runs cos statusline. Nothing to change.\n", *path)
		return nil
	}
	fmt.Fprint(stdout, setup.Diff(*path, *path+" (new)", old, r.Settings))
	fmt.Fprintln(stdout)
	for _, c := range r.Changes {
		fmt.Fprintln(stdout, "- "+c)
	}
	if !*apply {
		fmt.Fprintln(stdout, "\nNothing written. Run again with --apply to make this change.")
		return nil
	}
	backup, err := writeSettings(*path, old, r.Settings)
	if err != nil {
		return err
	}
	if backup != "" {
		fmt.Fprintf(stdout, "\nBacked up the old settings to %s\n", backup)
	}
	fmt.Fprintf(stdout, "Wrote %s. New Claude Code sessions send telemetry to the stack.\n", *path)
	return nil
}

// writeSettings backs up the old file, if there is one, and replaces it.
func writeSettings(path string, old, settings []byte) (backup string, err error) {
	// Write through a symlink, as dotfile managers use, not over it.
	if real, err := filepath.EvalSymlinks(path); err == nil {
		path = real
	}
	mode := fs.FileMode(0o600)
	if info, err := os.Stat(path); err == nil {
		mode = info.Mode().Perm()
		backup = path + ".cos-backup-" + now().Format("20060102-150405")
		if err := os.WriteFile(backup, old, mode); err != nil {
			return "", err
		}
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return "", err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".settings-*.json")
	if err != nil {
		return "", err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(settings); err != nil {
		_ = tmp.Close()
		return "", err
	}
	if err := tmp.Chmod(mode); err != nil {
		_ = tmp.Close()
		return "", err
	}
	if err := tmp.Close(); err != nil {
		return "", err
	}
	return backup, os.Rename(tmp.Name(), path)
}

// defaultSettingsPath is Claude Code's user settings file, which
// CLAUDE_CONFIG_DIR moves.
func defaultSettingsPath() string {
	if dir := os.Getenv("CLAUDE_CONFIG_DIR"); dir != "" {
		return filepath.Join(dir, "settings.json")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return filepath.Join(".claude", "settings.json")
	}
	return filepath.Join(home, ".claude", "settings.json")
}

// defaultCommand is the path of this binary, so the status line works even if
// cos is not on the PATH Claude Code runs with.
func defaultCommand() string {
	exe, err := os.Executable()
	if err != nil || strings.Contains(exe, "go-build") {
		return "cos"
	}
	if strings.ContainsAny(exe, " '\"\\$`") {
		return "'" + strings.ReplaceAll(exe, "'", `'\''`) + "'"
	}
	return exe
}
