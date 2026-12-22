package main

import (
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/syedshariq-a/claude-observability-stack/internal/doctor"
	"github.com/syedshariq-a/claude-observability-stack/internal/otlpsend"
)

// errChecksFailed makes cos exit 1 without printing anything more.
var errChecksFailed = errors.New("some checks failed")

func runDoctor(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	fs := newFlags("doctor", "Check each piece between Claude Code and the dashboards, and say how to fix what is wrong.", stderr)
	path := fs.String("settings", defaultSettingsPath(), "Claude Code user settings `file`")
	endpoint := fs.String("endpoint", otlpsend.DefaultEndpoint, "OTLP/HTTP `URL` Claude Code should send to")
	if err := parseFlags(fs, args); err != nil {
		return err
	}
	checks := doctor.Run(ctx, doctor.Config{SettingsPath: *path, Endpoint: *endpoint})
	width := 0
	for _, c := range checks {
		width = max(width, len(c.Name))
	}
	for _, c := range checks {
		fmt.Fprintf(stdout, "%-4s  %-*s  %s\n", c.Status, width, c.Name, c.Detail)
		if c.Fix != "" && c.Status != doctor.OK {
			fmt.Fprintf(stdout, "      %-*s  → %s\n", width, "", c.Fix)
		}
	}
	if doctor.Failed(checks) {
		return errChecksFailed
	}
	return nil
}
