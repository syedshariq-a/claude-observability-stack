package prom

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestQuery(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Query().Get("query") {
		case "vec":
			_, _ = w.Write([]byte(`{"status":"success","data":{"resultType":"vector","result":[
				{"metric":{"window":"5h"},"value":[1700000000.5,"0.43"]}]}}`))
		case "sc":
			_, _ = w.Write([]byte(`{"status":"success","data":{"resultType":"scalar","result":[1700000000,"2"]}}`))
		default:
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"status":"error","error":"parse error"}`))
		}
	}))
	defer srv.Close()
	c := Client{URL: srv.URL}
	ctx := context.Background()

	v, err := c.Query(ctx, "vec", time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if len(v) != 1 || v[0].Labels["window"] != "5h" || v[0].Value != 0.43 || v[0].Time.Unix() != 1700000000 {
		t.Errorf("vector = %+v", v)
	}
	s, err := c.Query(ctx, "sc", time.Unix(5, 0))
	if err != nil || len(s) != 1 || s[0].Value != 2 {
		t.Errorf("scalar = %+v, %v", s, err)
	}
	if _, err := c.Query(ctx, "bad", time.Time{}); err == nil {
		t.Error("want an error for a failed query")
	}
}
