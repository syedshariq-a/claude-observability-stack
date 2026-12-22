// Package fixture turns raw OpenTelemetry captures from Claude Code into
// fixtures that are safe to commit, and checks that committed fixtures stay so.
//
// Scrubbing works by allowlist: an attribute is kept only if it is named here.
// Anything Claude Code adds in a later version is dropped until reviewed.
package fixture

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
)

// RedactedValue is what Claude Code sends in place of prompt and response text
// while prompt logging is off.
const RedactedValue = "<REDACTED>"

var keepResource = set("service.name", "service.version", "os.type", "host.arch")

var keepDatapoint = set(
	"type", "model", "canonical_model", "query_source", "speed", "effort",
	"start_type", "decision", "tool_name", "source", "language",
	"anthropic.plan", "anthropic.provider", "anthropic.custom_base_url", "terminal.type",
)

var keepLog = set(
	"event.name", "event.sequence", "event.timestamp",
	"model", "canonical_model", "query_source", "speed", "effort",
	"duration_ms", "ttft_ms", "attempt", "status_code", "success", "error_type",
	"input_tokens", "output_tokens", "cache_read_tokens", "cache_creation_tokens",
	"cache_creation_5m_tokens", "cache_creation_1h_tokens", "cache_outcome", "cache_ttl",
	"cost_usd", "cost_usd_micros", "context_window_size",
	"tool_name", "decision", "source", "tool_source", "permission_mode",
	"tool_input_size_bytes", "tool_result_size_bytes", "prompt_length", "response_length",
	"anthropic.plan", "anthropic.provider", "anthropic.custom_base_url", "terminal.type",
)

// keptOnlyIfRedacted are text attributes kept only when they hold RedactedValue,
// so fixtures show that redaction happened without ever holding text.
var keptOnlyIfRedacted = set("prompt", "prompt_text", "response")

// dropEvents are events that describe the owner's machine (plugins, MCP servers,
// managed settings) rather than usage.
var dropEvents = set(
	"claude_code.plugin_loaded", "claude_code.mcp_server_connection",
	"claude_code.managed_settings_resolved",
)

// Placeholders replaces real identifiers with stable, numbered stand-ins.
type Placeholders struct {
	seen map[string]string
	next map[string]int
}

// NewPlaceholders returns an empty set of placeholders.
func NewPlaceholders() *Placeholders {
	return &Placeholders{seen: map[string]string{}, next: map[string]int{}}
}

func (p *Placeholders) get(prefix, real string) string {
	key := prefix + "\x00" + real
	if v, ok := p.seen[key]; ok {
		return v
	}
	p.next[prefix]++
	v := prefix + "-" + strconv.Itoa(p.next[prefix])
	p.seen[key] = v
	return v
}

var placeholderPrefix = map[string]string{"session.id": "session", "prompt.id": "prompt"}

// ScrubLine scrubs one line of the collector's file exporter output
// (an OTLP JSON export request for metrics or logs).
func ScrubLine(line []byte, ph *Placeholders) ([]byte, error) {
	dec := json.NewDecoder(bytes.NewReader(line))
	dec.UseNumber()
	var doc map[string]any
	if err := dec.Decode(&doc); err != nil {
		return nil, fmt.Errorf("decode: %w", err)
	}
	switch {
	case doc["resourceMetrics"] != nil:
		for _, rm := range list(doc["resourceMetrics"]) {
			scrubResource(rm)
			for _, sm := range list(obj(rm)["scopeMetrics"]) {
				for _, m := range list(obj(sm)["metrics"]) {
					for _, kind := range []string{"sum", "gauge", "histogram"} {
						body := obj(obj(m)[kind])
						for _, dp := range list(body["dataPoints"]) {
							obj(dp)["attributes"] = filterAttrs(list(obj(dp)["attributes"]), keepDatapoint, ph)
						}
					}
				}
			}
		}
	case doc["resourceLogs"] != nil:
		for _, rl := range list(doc["resourceLogs"]) {
			scrubResource(rl)
			for _, sl := range list(obj(rl)["scopeLogs"]) {
				kept := []any{}
				for _, lr := range list(obj(sl)["logRecords"]) {
					rec := obj(lr)
					body, _ := obj(rec["body"])["stringValue"].(string)
					if dropEvents[body] {
						continue
					}
					rec["attributes"] = filterAttrs(list(rec["attributes"]), keepLog, ph)
					kept = append(kept, rec)
				}
				obj(sl)["logRecords"] = kept
			}
		}
	default:
		return nil, errors.New("neither metrics nor logs")
	}
	var out bytes.Buffer
	enc := json.NewEncoder(&out)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(doc); err != nil {
		return nil, err
	}
	return bytes.TrimRight(out.Bytes(), "\n"), nil
}

func scrubResource(r any) {
	res := obj(obj(r)["resource"])
	kept := []any{}
	for _, a := range list(res["attributes"]) {
		if k, _ := obj(a)["key"].(string); keepResource[k] {
			kept = append(kept, a)
		}
	}
	res["attributes"] = kept
}

func filterAttrs(attrs []any, allow map[string]bool, ph *Placeholders) []any {
	kept := make([]any, 0, len(attrs))
	for _, a := range attrs {
		attr := obj(a)
		key, _ := attr["key"].(string)
		val := obj(attr["value"])
		switch {
		case placeholderPrefix[key] != "":
			s, _ := val["stringValue"].(string)
			attr["value"] = map[string]any{"stringValue": ph.get(placeholderPrefix[key], s)}
		case keptOnlyIfRedacted[key]:
			if val["stringValue"] != RedactedValue {
				continue
			}
		case !allow[key]:
			continue
		}
		kept = append(kept, attr)
	}
	return kept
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

func set(keys ...string) map[string]bool {
	m := make(map[string]bool, len(keys))
	for _, k := range keys {
		m[k] = true
	}
	return m
}
