// Package demo produces telemetry for demonstrations and tests: replays of the
// recorded fixtures, moved to the present.
package demo

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"path"
	"sort"
	"strconv"
	"time"

	cos "github.com/syedshariq-a/claude-observability-stack"
	"github.com/syedshariq-a/claude-observability-stack/internal/otlpsend"
)

const recordedRoot = "testdata/recorded"

// Payload is one OTLP JSON export request, decoded generically so it can be
// moved in time and relabelled without losing fields this package does not know.
type Payload struct {
	Signal otlpsend.Signal
	Doc    map[string]any
}

// Recording is the metrics and logs of one recorded run.
type Recording struct {
	Name     string
	Payloads []Payload
}

// Recordings lists the recorded runs that have OTLP data.
func Recordings() ([]string, error) {
	entries, err := fs.ReadDir(cos.Recorded, recordedRoot)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, e := range entries {
		if _, err := fs.Stat(cos.Recorded, path.Join(recordedRoot, e.Name(), "metrics.jsonl")); err == nil {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	return names, nil
}

// Load reads one recorded run.
func Load(name string) (Recording, error) {
	rec := Recording{Name: name}
	for _, sig := range []otlpsend.Signal{otlpsend.Metrics, otlpsend.Logs} {
		data, err := fs.ReadFile(cos.Recorded, path.Join(recordedRoot, name, string(sig)+".jsonl"))
		if err != nil {
			return rec, err
		}
		sc := bufio.NewScanner(bytes.NewReader(data))
		sc.Buffer(make([]byte, 0, 1<<20), 16<<20)
		for sc.Scan() {
			if len(bytes.TrimSpace(sc.Bytes())) == 0 {
				continue
			}
			dec := json.NewDecoder(bytes.NewReader(sc.Bytes()))
			dec.UseNumber()
			var doc map[string]any
			if err := dec.Decode(&doc); err != nil {
				return rec, fmt.Errorf("%s/%s: %w", name, sig, err)
			}
			rec.Payloads = append(rec.Payloads, Payload{Signal: sig, Doc: doc})
		}
	}
	return rec, nil
}

// Clone returns a deep copy, so one recording can be replayed several ways.
func (r Recording) Clone() Recording {
	out := Recording{Name: r.Name, Payloads: make([]Payload, len(r.Payloads))}
	for i, p := range r.Payloads {
		b, _ := json.Marshal(p.Doc)
		dec := json.NewDecoder(bytes.NewReader(b))
		dec.UseNumber()
		var doc map[string]any
		_ = dec.Decode(&doc)
		out.Payloads[i] = Payload{Signal: p.Signal, Doc: doc}
	}
	return out
}

var timeKeys = []string{"timeUnixNano", "startTimeUnixNano", "observedTimeUnixNano"}

// Newest is the latest timestamp in the recording.
func (r Recording) Newest() time.Time {
	var newest int64
	r.eachRecord(func(rec map[string]any) {
		for _, k := range timeKeys {
			if n := nanos(rec[k]); n > newest {
				newest = n
			}
		}
	})
	return time.Unix(0, newest)
}

// ShiftTo moves every timestamp by the same amount so the newest lands at t.
func (r Recording) ShiftTo(t time.Time) {
	d := t.UnixNano() - r.Newest().UnixNano()
	r.eachRecord(func(rec map[string]any) {
		for _, k := range timeKeys {
			if n := nanos(rec[k]); n > 0 {
				rec[k] = strconv.FormatInt(n+d, 10)
			}
		}
		for _, a := range list(rec["attributes"]) {
			attr := obj(a)
			if attr["key"] != "event.timestamp" {
				continue
			}
			v := obj(attr["value"])
			if s, ok := v["stringValue"].(string); ok {
				if ts, err := time.Parse(time.RFC3339Nano, s); err == nil {
					v["stringValue"] = ts.Add(time.Duration(d)).UTC().Format("2006-01-02T15:04:05.000Z")
				}
			}
		}
	})
}

// RenameSessions rewrites every session.id with rename.
func (r Recording) RenameSessions(rename func(string) string) {
	r.eachRecord(func(rec map[string]any) {
		for _, a := range list(rec["attributes"]) {
			attr := obj(a)
			if attr["key"] == "session.id" {
				s, _ := obj(attr["value"])["stringValue"].(string)
				attr["value"] = map[string]any{"stringValue": rename(s)}
			}
		}
	})
}

// Send posts every payload to the collector at endpoint.
func (r Recording) Send(ctx context.Context, client *http.Client, endpoint string) error {
	for _, p := range r.Payloads {
		body, err := json.Marshal(p.Doc)
		if err != nil {
			return err
		}
		if err := otlpsend.Post(ctx, client, endpoint, p.Signal, body); err != nil {
			return fmt.Errorf("%s: %w", r.Name, err)
		}
	}
	return nil
}

// eachRecord calls f for every metric data point and every log record.
func (r Recording) eachRecord(f func(map[string]any)) {
	for _, p := range r.Payloads {
		for _, rm := range list(p.Doc["resourceMetrics"]) {
			for _, sm := range list(obj(rm)["scopeMetrics"]) {
				for _, m := range list(obj(sm)["metrics"]) {
					for _, kind := range []string{"sum", "gauge", "histogram"} {
						for _, dp := range list(obj(obj(m)[kind])["dataPoints"]) {
							f(obj(dp))
						}
					}
				}
			}
		}
		for _, rl := range list(p.Doc["resourceLogs"]) {
			for _, sl := range list(obj(rl)["scopeLogs"]) {
				for _, lr := range list(obj(sl)["logRecords"]) {
					f(obj(lr))
				}
			}
		}
	}
}

func nanos(v any) int64 {
	var s string
	switch t := v.(type) {
	case string:
		s = t
	case json.Number:
		s = t.String()
	default:
		return 0
	}
	n, _ := strconv.ParseInt(s, 10, 64)
	return n
}

func obj(v any) map[string]any {
	m, _ := v.(map[string]any)
	if m == nil {
		return map[string]any{}
	}
	return m
}

func list(v any) []any {
	l, _ := v.([]any)
	return l
}

// ReplayAll sends every recording, spaced two minutes apart and ending at now.
// Each replay gets its own session IDs, so replaying twice adds to the data
// instead of overwriting it. sent, if not nil, is called after each recording.
func ReplayAll(ctx context.Context, client *http.Client, endpoint string, now time.Time, sent func(name string)) error {
	names, err := Recordings()
	if err != nil {
		return err
	}
	run := now.Format("150405")
	for i, name := range names {
		rec, err := Load(name)
		if err != nil {
			return err
		}
		rec.ShiftTo(now.Add(-time.Duration(len(names)-i) * 2 * time.Minute))
		rec.RenameSessions(func(s string) string { return "demo-" + run + "-" + name + "-" + s })
		if err := rec.Send(ctx, client, endpoint); err != nil {
			return err
		}
		if sent != nil {
			sent(name)
		}
	}
	return nil
}
