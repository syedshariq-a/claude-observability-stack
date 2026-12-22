package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// The report's content has golden tests in internal/report; this checks the
// command talks to Prometheus and picks the format.
func TestReportCommand(t *testing.T) {
	var asked int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked++
		if r.FormValue("query") == "cos:plan_used:ratio" {
			fmt.Fprint(w, `{"status":"success","data":{"resultType":"vector","result":[{"metric":{"window":"5h"},"value":[1,"0.5"]}]}}`)
			return
		}
		fmt.Fprint(w, `{"status":"success","data":{"resultType":"vector","result":[]}}`)
	}))
	t.Cleanup(srv.Close)

	code, out, errOut := runCos(t, "report", "--prometheus", srv.URL)
	if code != 0 || !strings.Contains(out, "5-hour  50% used") {
		t.Errorf("exit %d: %s\n%s", code, errOut, out)
	}
	if asked != 11 {
		t.Errorf("%d queries", asked)
	}

	code, out, _ = runCos(t, "report", "--prometheus", srv.URL, "--json")
	var r struct {
		Plan []struct {
			Used float64 `json:"used_ratio"`
		} `json:"plan"`
	}
	if code != 0 || json.Unmarshal([]byte(out), &r) != nil || len(r.Plan) != 1 || r.Plan[0].Used != 0.5 {
		t.Errorf("exit %d: %s", code, out)
	}

	if code, _, errOut = runCos(t, "report", "--prometheus", "http://127.0.0.1:1"); code != 1 || errOut == "" {
		t.Errorf("Prometheus down: exit %d", code)
	}
}
