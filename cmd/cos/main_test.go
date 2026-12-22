package main

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestRun(t *testing.T) {
	tests := []struct {
		name       string
		args       []string
		wantCode   int
		wantStdout string
		wantStderr string
	}{
		{name: "no command", args: nil, wantCode: 2, wantStderr: "Usage: cos"},
		{name: "version", args: []string{"version"}, wantCode: 0, wantStdout: "cos dev"},
		{name: "version flag", args: []string{"--version"}, wantCode: 0, wantStdout: "cos dev"},
		{name: "help", args: []string{"--help"}, wantCode: 0, wantStdout: "demo"},
		{name: "unknown", args: []string{"nope"}, wantCode: 2, wantStderr: `unknown command "nope"`},
		{name: "bad flag", args: []string{"demo", "--nope"}, wantCode: 2, wantStderr: "Usage: cos demo"},
		{name: "demo, no collector", args: []string{"demo", "--endpoint", "http://127.0.0.1:1"}, wantCode: 1, wantStderr: "cos demo:"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			if got := run(context.Background(), tt.args, &stdout, &stderr); got != tt.wantCode {
				t.Errorf("exit code = %d, want %d (stderr %q)", got, tt.wantCode, stderr.String())
			}
			if !strings.Contains(stdout.String(), tt.wantStdout) {
				t.Errorf("stdout = %q, want it to contain %q", stdout.String(), tt.wantStdout)
			}
			if !strings.Contains(stderr.String(), tt.wantStderr) {
				t.Errorf("stderr = %q, want it to contain %q", stderr.String(), tt.wantStderr)
			}
		})
	}
}

func TestDemoSendsEveryRecording(t *testing.T) {
	var posts atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		posts.Add(1)
	}))
	defer srv.Close()
	var stdout, stderr bytes.Buffer
	if code := run(context.Background(), []string{"demo", "--replay", "--endpoint", srv.URL}, &stdout, &stderr); code != 0 {
		t.Fatalf("exit %d: %s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "sent interactive") || posts.Load() < 4 {
		t.Errorf("stdout %q, %d posts", stdout.String(), posts.Load())
	}
}

func TestDemoSendsSyntheticHistory(t *testing.T) {
	var posts atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		posts.Add(1)
	}))
	defer srv.Close()
	var stdout, stderr bytes.Buffer
	if code := run(context.Background(), []string{"demo", "--endpoint", srv.URL, "--duration", "30m"}, &stdout, &stderr); code != 0 {
		t.Fatalf("exit %d: %s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "Sent 30m0s of made-up history") || posts.Load() < 30 {
		t.Errorf("stdout %q, %d posts", stdout.String(), posts.Load())
	}
	for _, d := range []string{"0s", "3h"} {
		if code := run(context.Background(), []string{"demo", "--endpoint", srv.URL, "--duration", d}, &stdout, &stderr); code != 2 {
			t.Errorf("--duration %s: exit %d", d, code)
		}
	}
}
