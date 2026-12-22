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
	client := &http.Client{Timeout: 10 * time.Second}
	return demo.ReplayAll(ctx, client, *endpoint, time.Now(), func(name string) {
		fmt.Fprintf(stdout, "sent %s\n", name)
	})
}
