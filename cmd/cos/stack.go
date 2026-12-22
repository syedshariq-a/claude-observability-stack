package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/syedshariq-a/claude-observability-stack/internal/stack"
)

// runCommand is replaced in tests.
var runCommand stack.Runner = stack.Exec

const stackSummary = `Run the stack in Docker.

  up        write the stack's files and start it, building its images
  down      stop it; the data stays in Docker volumes
  status    show its containers
  password  print Grafana's admin password`

func runStack(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	fs := newFlags("stack <up|down|status|password>", stackSummary, stderr)
	dir := fs.String("dir", stack.DefaultDir(), "`directory` for the stack's files")
	if len(args) == 0 || strings.HasPrefix(args[0], "-") {
		fs.Usage()
		if len(args) > 0 && (args[0] == "-h" || args[0] == "--help" || args[0] == "-help") {
			return flag.ErrHelp
		}
		return errUsage
	}
	sub := args[0]
	switch sub {
	case "up", "down", "status", "password":
	default:
		fmt.Fprintf(stderr, "unknown stack command %q\n", sub)
		fs.Usage()
		return errUsage
	}
	if err := parseFlags(fs, args[1:]); err != nil {
		return err
	}
	compose := func(args ...string) error {
		return stack.Compose(ctx, runCommand, stdout, stderr, *dir, args...)
	}
	if sub != "up" {
		if _, err := os.Stat(stack.ComposeFile(*dir)); err != nil {
			return fmt.Errorf("no stack in %s: run `cos stack up` first", *dir)
		}
	}
	switch sub {
	case "up":
		if err := stack.Write(*dir); err != nil {
			return err
		}
		fmt.Fprintf(stderr, "Starting the stack from %s. The first start builds the images and takes a few minutes.\n", *dir)
		if err := compose("up", "-d", "--build", "--wait"); err != nil {
			return fmt.Errorf("docker compose up: %w (run `cos doctor` to see why)", err)
		}
		fmt.Fprint(stdout, `
The stack is running.

  Grafana       http://127.0.0.1:3000   user admin, password from: cos stack password
  Prometheus    http://127.0.0.1:9090
  Alertmanager  http://127.0.0.1:9093
  OTLP          http://127.0.0.1:4318

Next: cos setup, to point Claude Code at it.
`)
		return nil
	case "down":
		if err := compose("down"); err != nil {
			return err
		}
		fmt.Fprintf(stdout, "Stopped. The data is kept; to delete it too, run:\n  docker compose -f %s down --volumes\n", stack.ComposeFile(*dir))
		return nil
	case "status":
		return compose("ps")
	default: // password
		var b strings.Builder
		err := stack.Compose(ctx, runCommand, &b, stderr, *dir, "exec", "-T", "grafana", "cat", "/var/lib/grafana/cos-admin-password")
		if err != nil {
			return err
		}
		_, err = fmt.Fprintln(stdout, strings.TrimSpace(b.String()))
		return err
	}
}
