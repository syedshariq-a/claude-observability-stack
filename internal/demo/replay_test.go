package demo

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestRecordingsLoad(t *testing.T) {
	names, err := Recordings()
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{"print-default": true, "interactive": true, "tools": true}
	for _, n := range names {
		delete(want, n)
		rec, err := Load(n)
		if err != nil {
			t.Fatal(err)
		}
		if len(rec.Payloads) == 0 {
			t.Errorf("%s: no payloads", n)
		}
	}
	if len(want) > 0 {
		t.Errorf("missing recordings: %v", want)
	}
}

func TestShiftToAndRenameSessions(t *testing.T) {
	rec, err := Load("interactive")
	if err != nil {
		t.Fatal(err)
	}
	orig := rec.Clone()
	span := orig.Newest().Sub(oldest(orig))
	target := time.Date(2030, 1, 2, 3, 4, 5, 0, time.UTC)
	rec.ShiftTo(target)
	rec.RenameSessions(func(s string) string { return "x-" + s })

	if !rec.Newest().Equal(target) {
		t.Errorf("newest = %v, want %v", rec.Newest(), target)
	}
	if got := rec.Newest().Sub(oldest(rec)); got != span {
		t.Errorf("span changed from %v to %v", span, got)
	}
	b, _ := json.Marshal(rec.Payloads[len(rec.Payloads)-1].Doc)
	if !strings.Contains(string(b), `"x-session-1"`) || !strings.Contains(string(b), `"2030-01-02T`) {
		t.Errorf("logs not renamed or event.timestamp not moved: %.300s", b)
	}
	if orig.Newest().Equal(target) {
		t.Error("Clone shares data with the original")
	}
}

func TestSend(t *testing.T) {
	var mu sync.Mutex
	paths := map[string]int{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		mu.Lock()
		paths[r.URL.Path]++
		mu.Unlock()
	}))
	defer srv.Close()
	rec, err := Load("print-default")
	if err != nil {
		t.Fatal(err)
	}
	if err := rec.Send(context.Background(), srv.Client(), srv.URL); err != nil {
		t.Fatal(err)
	}
	if paths["/v1/metrics"] == 0 || paths["/v1/logs"] == 0 {
		t.Errorf("paths = %v", paths)
	}
}

func oldest(r Recording) time.Time {
	var o int64
	r.eachRecord(func(rec map[string]any) {
		for _, k := range timeKeys {
			if n := nanos(rec[k]); n > 0 && (o == 0 || n < o) {
				o = n
			}
		}
	})
	return time.Unix(0, o)
}
