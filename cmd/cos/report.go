package main

import (
	"context"
	"io"
	"net/http"
	"time"

	"github.com/syedshariq-a/claude-observability-stack/internal/prom"
	"github.com/syedshariq-a/claude-observability-stack/internal/report"
)

func runReport(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	fs := newFlags("report", "Summarize today's and this week's Claude Code usage and the plan windows now.", stderr)
	promURL := fs.String("prometheus", prom.DefaultURL, "Prometheus `URL`")
	asJSON := fs.Bool("json", false, "write JSON instead of text")
	if err := parseFlags(fs, args); err != nil {
		return err
	}
	q := prom.Client{URL: *promURL, HTTP: &http.Client{Timeout: 10 * time.Second}}
	r, err := report.Build(ctx, q, now().Truncate(time.Second))
	if err != nil {
		return err
	}
	if *asJSON {
		return r.WriteJSON(stdout)
	}
	return r.WriteText(stdout)
}
