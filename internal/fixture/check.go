package fixture

import (
	"bufio"
	"bytes"
	"encoding/json"
	"regexp"
)

// Leak describes something in a fixture that looks personal.
type Leak struct {
	Kind  string
	Match string
}

var patterns = []struct {
	kind string
	re   *regexp.Regexp
}{
	{"email address", regexp.MustCompile(`[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}`)},
	{"UUID", regexp.MustCompile(`(?i)[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}`)},
	{"file path", regexp.MustCompile(`(/Users/|/home/|/private/|/tmp/|/var/folders/|[A-Za-z]:\\\\)`)},
	{"request ID", regexp.MustCompile(`req_[A-Za-z0-9]{10,}`)},
}

var (
	identityKeys = set("user.email", "user.account_uuid", "user.account_id", "user.id", "organization.id")
	sessionKeys  = set("session.id", "session_id")
	placeholder  = regexp.MustCompile(`^session-[0-9]+$`)
)

// FindLeaks reports anything in data that looks personal: email addresses,
// UUIDs, file paths and request IDs anywhere, and, in JSON documents (one
// document, or one per line), identity attributes, session IDs that are not
// placeholders, and prompt or response text that is not redacted.
func FindLeaks(data []byte) []Leak {
	var found []Leak
	for _, p := range patterns {
		for _, m := range p.re.FindAll(data, -1) {
			found = append(found, Leak{Kind: p.kind, Match: string(m)})
		}
	}
	for _, doc := range documents(data) {
		walk(doc, &found)
	}
	return found
}

func documents(data []byte) []any {
	var whole any
	if json.Unmarshal(data, &whole) == nil {
		return []any{whole}
	}
	var docs []any
	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(make([]byte, 0, 1<<20), 16<<20)
	for sc.Scan() {
		var d any
		if json.Unmarshal(sc.Bytes(), &d) == nil {
			docs = append(docs, d)
		}
	}
	return docs
}

func walk(v any, found *[]Leak) {
	switch t := v.(type) {
	case []any:
		for _, e := range t {
			walk(e, found)
		}
	case map[string]any:
		// An OTLP attribute: {"key": ..., "value": {"stringValue": ...}}.
		if key, ok := t["key"].(string); ok {
			s, _ := obj(t["value"])["stringValue"].(string)
			check(key, s, found)
		}
		for k, e := range t {
			if s, ok := e.(string); ok {
				check(k, s, found)
			}
			walk(e, found)
		}
	}
}

func check(key, value string, found *[]Leak) {
	switch {
	case identityKeys[key]:
		*found = append(*found, Leak{Kind: "identity attribute", Match: key})
	case sessionKeys[key] && !placeholder.MatchString(value):
		*found = append(*found, Leak{Kind: "session ID", Match: value})
	case keptOnlyIfRedacted[key] && value != "" && value != RedactedValue:
		*found = append(*found, Leak{Kind: "prompt or response text", Match: key})
	}
}
