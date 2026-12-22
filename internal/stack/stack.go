// Package stack writes the stack's files, which the cos binary carries, to a
// directory on disk and runs Docker Compose on them.
package stack

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"

	"github.com/syedshariq-a/claude-observability-stack/deploy"
)

// marker names the file that marks a directory as one cos wrote, so cos never
// clears a directory it did not make.
const marker = ".cos-stack"

// top lists the directories Write owns inside the stack directory.
var top = []string{"compose", "rules", "dashboards"}

// DefaultDir is $XDG_DATA_HOME/claude-observability-stack, or
// ~/.local/share/claude-observability-stack.
func DefaultDir() string {
	base := os.Getenv("XDG_DATA_HOME")
	if base == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "claude-observability-stack"
		}
		base = filepath.Join(home, ".local", "share")
	}
	return filepath.Join(base, "claude-observability-stack")
}

// Write replaces the stack's files in dir with the ones this binary carries,
// so an upgraded cos brings its own configuration. Docker's volumes, which
// hold the data, are not in dir and are not touched.
func Write(dir string) error {
	return write(dir, deploy.Files)
}

func write(dir string, files fs.FS) error {
	entries, err := os.ReadDir(dir)
	switch {
	case errors.Is(err, os.ErrNotExist):
	case err != nil:
		return err
	case len(entries) > 0:
		if _, err := os.Stat(filepath.Join(dir, marker)); err != nil {
			return fmt.Errorf("%s is not empty and was not made by cos; choose another directory", dir)
		}
	}
	// Directories and files are readable by all: Docker reads them as the
	// build context, and a build copies their modes into the images.
	if err := os.MkdirAll(dir, 0o755); err != nil { //nolint:gosec // see above
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, marker), []byte("Written by cos stack up. Replaced on each run.\n"), 0o644); err != nil { //nolint:gosec // see above
		return err
	}
	for _, t := range top {
		if err := os.RemoveAll(filepath.Join(dir, t)); err != nil {
			return err
		}
	}
	return fs.WalkDir(files, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || p == "." {
			return err
		}
		target := filepath.Join(dir, filepath.FromSlash(p))
		if d.IsDir() {
			return os.MkdirAll(target, 0o755) //nolint:gosec // see above
		}
		data, err := fs.ReadFile(files, p)
		if err != nil {
			return err
		}
		return os.WriteFile(target, data, 0o644) //nolint:gosec // see above
	})
}

// ComposeFile is the compose file inside a stack directory.
func ComposeFile(dir string) string {
	return filepath.Join(dir, filepath.FromSlash(path.Join("compose", "compose.yaml")))
}

// Runner runs a command, with its output going to the given writers.
type Runner func(ctx context.Context, stdout, stderr io.Writer, name string, args ...string) error

// Exec runs commands for real.
func Exec(ctx context.Context, stdout, stderr io.Writer, name string, args ...string) error {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Stdout, cmd.Stderr = stdout, stderr
	return cmd.Run()
}

// Compose runs docker compose on the stack in dir.
func Compose(ctx context.Context, run Runner, stdout, stderr io.Writer, dir string, args ...string) error {
	return run(ctx, stdout, stderr, "docker", append([]string{"compose", "-f", ComposeFile(dir)}, args...)...)
}
