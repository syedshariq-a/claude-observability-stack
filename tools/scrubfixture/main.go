// Command scrubfixture turns a raw capture from the collector's file exporter
// into a committed fixture: scrubfixture <capture-dir> <fixture-dir>.
//
// It reads metrics.jsonl and logs.jsonl, keeps only allowlisted attributes,
// replaces session and prompt IDs with placeholders, and refuses to write
// anything that still looks personal.
package main

import (
	"bufio"
	"bytes"
	"fmt"
	"os"
	"path/filepath"

	"github.com/syedshariq-a/claude-observability-stack/internal/fixture"
)

func main() {
	if len(os.Args) != 3 {
		fmt.Fprintln(os.Stderr, "usage: scrubfixture <capture-dir> <fixture-dir>")
		os.Exit(2)
	}
	if err := run(os.Args[1], os.Args[2]); err != nil {
		fmt.Fprintln(os.Stderr, "scrubfixture:", err)
		os.Exit(1)
	}
}

func run(in, out string) error {
	ph := fixture.NewPlaceholders()
	if err := os.MkdirAll(out, 0o750); err != nil {
		return err
	}
	for _, name := range []string{"metrics.jsonl", "logs.jsonl"} {
		raw, err := os.ReadFile(filepath.Join(in, name))
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return err
		}
		var buf bytes.Buffer
		sc := bufio.NewScanner(bytes.NewReader(raw))
		sc.Buffer(make([]byte, 0, 1<<20), 16<<20)
		for sc.Scan() {
			if len(bytes.TrimSpace(sc.Bytes())) == 0 {
				continue
			}
			line, err := fixture.ScrubLine(sc.Bytes(), ph)
			if err != nil {
				return fmt.Errorf("%s: %w", name, err)
			}
			buf.Write(line)
			buf.WriteByte('\n')
		}
		if err := sc.Err(); err != nil {
			return err
		}
		if leaks := fixture.FindLeaks(buf.Bytes()); len(leaks) > 0 {
			return fmt.Errorf("%s still looks personal after scrubbing: %+v", name, leaks)
		}
		if err := os.WriteFile(filepath.Join(out, name), buf.Bytes(), 0o600); err != nil {
			return err
		}
	}
	return nil
}
