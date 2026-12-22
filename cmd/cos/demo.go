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
	fs := newFlags("demo", "Send made-up Claude Code telemetry and plan readings to the stack, so the dashboards have something to show.\n"+
		"Use it on a stack you keep for demonstrations: the data looks real and stays for the retention period.", stderr)
	endpoint := fs.String("endpoint", otlpsend.DefaultEndpoint, "OTLP/HTTP `URL` of the collector")
	span := fs.Duration("duration", demo.MaxBackfill, "how far back the made-up history starts (at most 1h55m)")
	live := fs.Bool("live", false, "keep sending, as an active session would, until interrupted, so plan alerts can fire")
	seed := fs.Uint64("seed", 1, "seed for the made-up data; the same seed gives the same data")
	replay := fs.Bool("replay", false, "send the recorded Claude Code sessions instead, moved to the present")
	if err := parseFlags(fs, args); err != nil {
		return err
	}
	client := &http.Client{Timeout: 10 * time.Second}
	end := now()
	if *replay {
		return demo.ReplayAll(ctx, client, *endpoint, end, func(name string) {
			fmt.Fprintf(stdout, "sent %s\n", name)
		})
	}
	if *span <= 0 || *span > demo.MaxBackfill {
		fmt.Fprintf(stderr, "--duration must be more than 0 and at most %s: Prometheus refuses older samples\n", demo.MaxBackfill)
		return errUsage
	}
	g := demo.NewSynthetic(end.Add(-*span), end, *seed)
	rec := g.Backfill(end)
	if err := rec.Send(ctx, client, *endpoint); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "Sent %s of made-up history (%d exports).\n", span.String(), len(rec.Payloads))
	if !*live {
		fmt.Fprintln(stdout, "Plan readings stop counting after 5 minutes; run with --live to keep them current.")
		return nil
	}
	fmt.Fprintln(stdout, "Sending live data every 15 seconds. Press Ctrl-C to stop.")
	return g.Live(ctx, client, *endpoint, end, func(t time.Time, n int) {
		fmt.Fprintf(stdout, "%s sent %d exports\n", t.Format("15:04:05"), n)
	})
}
