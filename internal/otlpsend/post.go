// Package otlpsend sends OTLP data over HTTP with JSON encoding, using only the
// standard library.
package otlpsend

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// DefaultEndpoint is the local collector's OTLP/HTTP address.
const DefaultEndpoint = "http://127.0.0.1:4318"

// Signal is the kind of OTLP data, which picks the URL path.
type Signal string

// The signals this package sends.
const (
	Metrics Signal = "metrics"
	Logs    Signal = "logs"
)

// Post sends one OTLP JSON export request to endpoint (for example
// http://127.0.0.1:4318) and fails unless the receiver accepts it.
func Post(ctx context.Context, client *http.Client, endpoint string, signal Signal, body []byte) error {
	url := strings.TrimRight(endpoint, "/") + "/v1/" + string(signal)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	msg, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
	if resp.StatusCode/100 != 2 {
		return fmt.Errorf("%s: %s: %s", url, resp.Status, bytes.TrimSpace(msg))
	}
	return nil
}
