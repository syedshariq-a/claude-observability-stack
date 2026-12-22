package setup

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/syedshariq-a/claude-observability-stack/internal/otlpsend"
)

// Options says what Plan changes.
type Options struct {
	// Endpoint is the collector's OTLP/HTTP endpoint.
	Endpoint string
	// Command runs cos, such as "/usr/local/bin/cos".
	Command string
	// LogPrompts turns on prompt logging (OTEL_LOG_USER_PROMPTS=1). Off by default.
	LogPrompts bool
}

// Result is the settings file after Plan, and what changed in it.
type Result struct {
	Settings []byte
	Changes  []string
}

// Changed reports whether Plan changed anything.
func (r Result) Changed() bool { return len(r.Changes) > 0 }

// Plan returns settings with Claude Code's telemetry pointed at the stack and
// the status line running cos. It changes nothing that is already right, so
// running it twice changes nothing the second time.
func Plan(settings []byte, opts Options) (Result, error) {
	root, err := parseObject(settings)
	if err != nil {
		return Result{}, fmt.Errorf("reading settings: %w", err)
	}
	var changes []string

	env := newObject()
	if raw, ok := root.get("env"); ok {
		if env, err = parseObject(raw); err != nil {
			return Result{}, fmt.Errorf("reading settings \"env\": %w", err)
		}
	}
	envString := func(key string) string {
		raw, ok := env.get(key)
		if !ok {
			return ""
		}
		var s string
		if json.Unmarshal(raw, &s) != nil {
			return string(raw)
		}
		return s
	}
	setEnv := func(key, value string) {
		if _, ok := env.get(key); ok && envString(key) == value {
			return
		}
		was := envString(key)
		env.set(key, rawString(value))
		if was == "" {
			changes = append(changes, fmt.Sprintf("set %s=%s", key, value))
		} else {
			changes = append(changes, fmt.Sprintf("change %s from %s to %s", key, was, value))
		}
	}
	setEnv("CLAUDE_CODE_ENABLE_TELEMETRY", "1")
	setEnv("OTEL_METRICS_EXPORTER", withOTLP(envString("OTEL_METRICS_EXPORTER")))
	setEnv("OTEL_LOGS_EXPORTER", withOTLP(envString("OTEL_LOGS_EXPORTER")))
	setEnv("OTEL_EXPORTER_OTLP_PROTOCOL", "http/protobuf")
	setEnv("OTEL_EXPORTER_OTLP_ENDPOINT", opts.Endpoint)
	// Delta is Claude Code's default; setting it means a change of default
	// cannot silently break the totals (docs/adr/0003).
	setEnv("OTEL_EXPORTER_OTLP_METRICS_TEMPORALITY_PREFERENCE", "delta")
	// cos statusline reads its own variable. Claude Code sets env for the
	// processes it starts, the status line command among them.
	if opts.Endpoint != otlpsend.DefaultEndpoint || envString("COS_OTLP_ENDPOINT") != "" {
		setEnv("COS_OTLP_ENDPOINT", opts.Endpoint)
	}
	if opts.LogPrompts {
		setEnv("OTEL_LOG_USER_PROMPTS", "1")
		// Response text follows the prompt setting unless set on its own.
		// --log-prompts means prompts only.
		if envString("OTEL_LOG_ASSISTANT_RESPONSES") == "" {
			setEnv("OTEL_LOG_ASSISTANT_RESPONSES", "0")
		}
	}
	if len(changes) > 0 {
		data, err := env.marshal()
		if err != nil {
			return Result{}, err
		}
		root.set("env", json.RawMessage(data))
	}

	line, change, err := statusLine(root, opts.Command)
	if err != nil {
		return Result{}, err
	}
	if change != "" {
		root.set("statusLine", line)
		changes = append(changes, change)
	}

	if len(changes) == 0 {
		return Result{Settings: settings}, nil
	}
	out, err := root.marshal()
	if err != nil {
		return Result{}, err
	}
	return Result{Settings: append(out, '\n'), Changes: changes}, nil
}

// withOTLP adds otlp to a comma-separated exporter list, keeping the others.
func withOTLP(v string) string {
	var out []string
	for e := range strings.SplitSeq(v, ",") {
		if e = strings.TrimSpace(e); e != "" && e != "none" {
			out = append(out, e)
		}
	}
	if !slices.Contains(out, "otlp") {
		out = append(out, "otlp")
	}
	return strings.Join(out, ",")
}

// statusLine returns the statusLine setting that runs cos. An existing status
// line command is kept: cos runs it and shows its output after its own.
func statusLine(root *object, command string) (json.RawMessage, string, error) {
	want := command + " statusline"
	raw, ok := root.get("statusLine")
	if !ok {
		line := newObject()
		line.set("type", rawString("command"))
		line.set("command", rawString(want))
		data, err := line.marshal()
		return data, "set statusLine to run " + want, err
	}
	line, err := parseObject(raw)
	if err != nil {
		return nil, "", fmt.Errorf("reading settings \"statusLine\": %w", err)
	}
	var old string
	if c, ok := line.get("command"); ok {
		if err := json.Unmarshal(c, &old); err != nil {
			return nil, "", fmt.Errorf("reading settings \"statusLine.command\": %w", err)
		}
	}
	if IsCos(old) {
		return nil, "", nil
	}
	cmd, change := want, "set statusLine to run "+want
	if strings.TrimSpace(old) != "" {
		cmd = want + " --wrap " + shellQuote(old)
		change = "change statusLine to run cos, which still runs the existing command: " + old
	}
	line.set("type", rawString("command"))
	line.set("command", rawString(cmd))
	data, err := line.marshal()
	return data, change, err
}

// IsCos reports whether a status line command already runs cos statusline.
func IsCos(command string) bool {
	fields := strings.Fields(command)
	for i := 0; i+1 < len(fields); i++ {
		// A path with spaces is quoted, and splits across fields.
		f := strings.Trim(fields[i], `'"`)
		name := f[strings.LastIndex(f, "/")+1:]
		if name == "cos" && strings.Trim(fields[i+1], `'"`) == "statusline" {
			return true
		}
	}
	return false
}
