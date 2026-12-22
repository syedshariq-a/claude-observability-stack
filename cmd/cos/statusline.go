package main

import (
	"context"
	"io"
	"os"

	"github.com/syedshariq-a/claude-observability-stack/internal/statusline"
)

func runStatusline(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	fs := newFlags("statusline",
		"Status line command for Claude Code: prints plan usage and sends it to the collector.\n"+
			"Reads Claude Code's status line JSON on stdin and always exits 0.", stderr)
	wrap := fs.String("wrap", "", "run this `command` as well (your existing status line) and show its output first")
	if err := parseFlags(fs, args); err != nil {
		return err
	}
	cfg := statusline.ConfigFromEnv()
	cfg.Wrap = *wrap
	statusline.Run(ctx, cfg, stdinReader(), stdout)
	return nil
}

// stdinReader is replaced in tests.
var stdinReader = func() io.Reader { return os.Stdin }
