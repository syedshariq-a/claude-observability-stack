package main

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/syedshariq-a/claude-observability-stack/internal/demo"
	"github.com/syedshariq-a/claude-observability-stack/internal/otlpsend"
)

func runDemo(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	fs := newFlags("demo", "Replay the recorded Claude Code sessions into the local stack, moved to the present.", stderr)
	endpoint := fs.String("endpoint", otlpsend.DefaultEndpoint, "OTLP/HTTP `URL` of the collector")
	if err := parseFlags(fs, args); err != nil {
		return err
	}
	names, err := demo.Recordings()
	if err != nil {
		return err
	}
	client := &http.Client{Timeout: 10 * time.Second}
	now := time.Now()
	run := now.Format("150405")
	for i, name := range names {
		rec, err := demo.Load(name)
		if err != nil {
			return err
		}
		// Space the sessions out, and give each replay its own session IDs so
		// running the demo twice adds to the data instead of overwriting it.
		rec.ShiftTo(now.Add(-time.Duration(len(names)-i) * 2 * time.Minute))
		rec.RenameSessions(func(s string) string { return "demo-" + run + "-" + name + "-" + s })
		if err := rec.Send(ctx, client, *endpoint); err != nil {
			return err
		}
		fmt.Fprintf(stdout, "sent %s\n", name)
	}
	return nil
}
