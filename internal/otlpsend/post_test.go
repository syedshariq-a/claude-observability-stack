package otlpsend

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPost(t *testing.T) {
	var gotPath, gotType, gotBody string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotType = r.URL.Path, r.Header.Get("Content-Type")
		b, _ := io.ReadAll(r.Body)
		gotBody = string(b)
		if strings.Contains(gotBody, "bad") {
			http.Error(w, "nope", http.StatusBadRequest)
		}
	}))
	defer srv.Close()

	if err := Post(context.Background(), srv.Client(), srv.URL+"/", Logs, []byte(`{"ok":1}`)); err != nil {
		t.Fatal(err)
	}
	if gotPath != "/v1/logs" || gotType != "application/json" || gotBody != `{"ok":1}` {
		t.Errorf("got %s %s %s", gotPath, gotType, gotBody)
	}
	err := Post(context.Background(), srv.Client(), srv.URL, Metrics, []byte(`bad`))
	if err == nil || !strings.Contains(err.Error(), "400") || !strings.Contains(err.Error(), "nope") {
		t.Errorf("want a 400 error with the body, got %v", err)
	}
}
