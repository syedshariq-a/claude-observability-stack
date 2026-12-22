// Command benchstatusline measures how long `cos statusline` takes, as Claude
// Code sees it: a new process per run, JSON on stdin, until it exits.
//
//	benchstatusline -bin bin/cos -n 200
//
// It prints a Markdown table: the collector up (sending every run), up with the
// default 15 s throttle, and down (connection refused).
package main

import (
	"bytes"
	"context"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"time"
)

func main() {
	bin := flag.String("bin", "bin/cos", "path to the cos binary")
	n := flag.Int("n", 200, "runs per case")
	input := flag.String("input", "testdata/recorded/statusline/after-response.json", "status line JSON")
	up := flag.String("endpoint", "http://127.0.0.1:4318", "collector endpoint for the 'up' cases")
	flag.Parse()

	data, err := os.ReadFile(*input)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	cases := []struct {
		name string
		env  []string
	}{
		{"collector up, sending every run", []string{"COS_OTLP_ENDPOINT=" + *up, "COS_SEND_INTERVAL=0"}},
		{"collector up, default 15 s throttle", []string{"COS_OTLP_ENDPOINT=" + *up}},
		{"collector down (connection refused)", []string{"COS_OTLP_ENDPOINT=http://127.0.0.1:1", "COS_SEND_INTERVAL=0"}},
	}
	fmt.Println("| Case | Runs | p50 | p95 | max |")
	fmt.Println("| --- | --- | --- | --- | --- |")
	for _, c := range cases {
		cache, err := os.MkdirTemp("", "cos-bench-")
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		times := make([]time.Duration, 0, *n)
		for range *n {
			cmd := exec.CommandContext(context.Background(), *bin, "statusline")
			cmd.Stdin = bytes.NewReader(data)
			cmd.Env = append(os.Environ(), append(c.env, "COS_CACHE_DIR="+cache, "COS_ALERTMANAGER_URL=http://127.0.0.1:1")...)
			start := time.Now()
			if err := cmd.Run(); err != nil {
				fmt.Fprintln(os.Stderr, c.name, err)
				os.Exit(1)
			}
			times = append(times, time.Since(start))
		}
		_ = os.RemoveAll(cache)
		slices.Sort(times)
		fmt.Printf("| %s | %d | %s | %s | %s |\n", c.name, *n, ms(times[len(times)/2]), ms(times[len(times)*95/100]), ms(times[len(times)-1]))
	}
}

func ms(d time.Duration) string {
	return fmt.Sprintf("%.1f ms", float64(d.Microseconds())/1000)
}
